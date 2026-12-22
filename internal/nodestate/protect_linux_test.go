package nodestate

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func setupKeyring(t *testing.T) {
	t.Helper()
	previous := secretTool
	t.Cleanup(func() { secretTool = previous })
	// Integration tests can opt in to an isolated Secret Service session.
	if tool := os.Getenv("MANTICORE_TEST_SECRET_TOOL"); tool != "" {
		secretTool = tool
		return
	}
	secretTool = filepath.Join(t.TempDir(), "fake-secret-tool")
	// Only synthetic keys. Check the argument layout and stdin boundary.
	const helper = `#!/bin/sh
set -eu
case "$1" in
store) test "$#" = 8; cat > "$0.$6.$8" ;;
lookup) test "$#" = 7; cat "$0.$5.$7" ;;
clear) if test "$#" = 5; then rm -f "$0.$5."*; else rm -f "$0.$5.$7"; fi ;;
esac
`
	if err := os.WriteFile(secretTool, []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestKeyReadbackFailure(t *testing.T) {
	dir, id := t.TempDir(), rand.Text()
	previous := secretTool
	t.Cleanup(func() { secretTool = previous })
	secretTool = filepath.Join(t.TempDir(), "bad-secret-tool")
	const script = `#!/bin/sh
case "$1" in
store) cat >/dev/null; echo "$8" > "$0.ref" ;;
lookup) printf '%064d' 0 ;;
clear) test "$7" = "$(cat "$0.ref")" && rm "$0.ref" ;;
esac
`
	if err := os.WriteFile(secretTool, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, filename)
	original := []byte(`{"legacy":"YQ=="}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dir, id); !errors.Is(err, errKeyring) || !bytes.Equal(original, readFile(t, path)) {
		t.Fatal("migrated without confirming keyring entry")
	}
	if _, err := os.Stat(secretTool + ".ref"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed to retire unverified key")
	}
}

func TestMissingKeyringPreservesState(t *testing.T) {
	setupKeyring(t)
	dir, id := t.TempDir(), rand.Text()
	path := filepath.Join(dir, filename)
	original := []byte(`{"legacy":"YQ=="}`)
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	tool := secretTool
	secretTool = "/nonexistent/secret-tool"
	if err := Migrate(dir, id); !errors.Is(err, errKeyring) || !bytes.Equal(original, readFile(t, path)) {
		t.Fatal("legacy state lost on failure")
	}
	if _, err := Open(t.TempDir(), id); !errors.Is(err, errKeyring) {
		t.Fatal("opened without keyring")
	}
	secretTool = tool
	if _, err := Open(dir, id); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{dir: 0700, path: 0600} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatal("unsafe permissions", err)
		}
	}
	sealed := readFile(t, path)
	if err := forgetKey(id); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, id); !errors.Is(err, errKeyring) || !bytes.Equal(sealed, readFile(t, path)) {
		t.Fatal("replaced a missing key or modified its state")
	}
}
