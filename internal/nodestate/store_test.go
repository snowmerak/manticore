package nodestate

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tailscale.com/ipn"
	tsstore "tailscale.com/ipn/store"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMigrateAndReopen(t *testing.T) {
	setupKeyring(t)
	dir, id := t.TempDir(), rand.Text()
	path := filepath.Join(dir, filename)
	old, err := tsstore.NewFileStore(t.Logf, path)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("synthetic-credential")
	if err := old.WriteState(ipn.MachineKeyStateKey, want); err != nil {
		t.Fatal(err)
	}
	if err := old.WriteState("profile-test", []byte{0, 1, 255}); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dir, id); err != nil {
		t.Fatal(err)
	}
	ciphertext := readFile(t, path)
	if !bytes.HasPrefix(ciphertext, []byte(header)) || bytes.Contains(ciphertext, []byte("profile-test")) {
		t.Fatal("legacy state not protected")
	}
	if err := Migrate(dir, id); err != nil || !bytes.Equal(readFile(t, path), ciphertext) {
		t.Fatal("repeated migration changed state", err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := s.ReadState("profile-test"); err != nil || !bytes.Equal(b, []byte{0, 1, 255}) {
		t.Fatal("missing profile state", err)
	}
	if err := s.WriteState("profile-test", nil); err != nil {
		t.Fatal(err)
	}
	input := []byte("second")
	if err := s.WriteState("new", input); err != nil {
		t.Fatal(err)
	}
	clear(input)
	out, err := s.ReadState("new")
	if err != nil || string(out) != "second" {
		t.Fatal("input was not copied")
	}
	clear(out)
	if b, _ := s.ReadState("new"); string(b) != "second" {
		t.Fatal("read exposed cached slice")
	}
	s, err = Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := s.ReadState(ipn.MachineKeyStateKey); err != nil || !bytes.Equal(b, want) {
		t.Fatal("machine key changed", err)
	}
	if _, err := s.ReadState("profile-test"); !errors.Is(err, ipn.ErrStateNotExist) {
		t.Fatal("deletion was not persisted", err)
	}
	if b, _ := s.ReadState("new"); string(b) != "second" {
		t.Fatal("write lost")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("unexpected backup or temporary file", err)
	}
	if err := Remove(dir, id); err != nil {
		t.Fatal(err)
	}
}

func TestRejectDamagedOrSwappedState(t *testing.T) {
	setupKeyring(t)
	dir, id := t.TempDir(), rand.Text()
	path := filepath.Join(dir, filename)
	if _, err := Open(dir, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Remove(dir, id) })
	sealed := readFile(t, path)
	if _, err := Open(dir, rand.Text()); err == nil {
		t.Fatal("opened under wrong profile")
	}
	sealed[len(sealed)-1] ^= 1
	for _, data := range [][]byte{sealed, sealed[:len(header)+1], []byte(header), nil,
		[]byte("null"), []byte("{"), []byte(`{"k":"!"}`), []byte("Manticore\x00state\x02")} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, id); err == nil || !bytes.Equal(data, readFile(t, path)) {
			t.Fatal("accepted or overwrote damaged data")
		}
	}
}

func TestWriteFailureDoesNotPublish(t *testing.T) {
	setupKeyring(t)
	dir, id := t.TempDir(), rand.Text()
	st, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Remove(dir, id) })
	s := st.(*store)
	before := readFile(t, s.path)
	s.path = dir
	if err := s.WriteState("key", []byte("test")); err == nil {
		t.Fatal("expected write error")
	}
	if _, err := s.ReadState("key"); !errors.Is(err, ipn.ErrStateNotExist) ||
		!bytes.Equal(before, readFile(t, filepath.Join(dir, filename))) {
		t.Fatal("failed update visible")
	}
}
