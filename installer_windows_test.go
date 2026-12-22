//go:build windows && !server

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

// Run a Wails event loop in a separate process with no visible UI, profiles
// or network connections. Its random ID isolates it from the real app.
func TestInstallerFixture(t *testing.T) {
	id := os.Getenv("MANTICORE_FIXTURE_ID")
	if id == "" {
		t.Skip("installer fixture only")
	}
	app := application.New(application.Options{
		Name:           "Manticore test",
		SingleInstance: &application.SingleInstanceOptions{UniqueID: id, OnSecondInstanceLaunch: func(application.SecondInstanceData) {}},
		OnShutdown: func() {
			time.Sleep(250 * time.Millisecond)
			if err := os.WriteFile("stopped", nil, 0600); err != nil {
				panic(err)
			}
		},
	})
	app.Event.OnApplicationEvent(events.Windows.ApplicationStarted, func(*application.ApplicationEvent) {
		if err := os.WriteFile("ready", nil, 0600); err != nil {
			panic(err)
		}
	})
	if err := app.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestInstallerShutdown(t *testing.T) {
	compiler, err := exec.LookPath("makensis.exe")
	if err != nil {
		compiler = filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS", "makensis.exe")
		if _, err := os.Stat(compiler); err != nil {
			t.Skip("NSIS is not installed")
		}
	}
	dir := t.TempDir()
	id := "manticore-test-" + rand.Text()
	macro, err := filepath.Abs("build/close-app.nsh")
	if err != nil {
		t.Fatal(err)
	}
	// This user-mode probe runs the installer macro, never the installer.
	script := fmt.Sprintf(`Unicode true
RequestExecutionLevel user
SilentInstall silent
OutFile "probe.exe"
InstallDir "$EXEDIR"
!include "%s"
Section
 !insertmacro CloseManticore "%s"
 IfFileExists "$INSTDIR\stopped" +2
 Abort
SectionEnd
`, macro, id)
	if err := os.WriteFile(filepath.Join(dir, "probe.nsi"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	compile := exec.CommandContext(ctx, compiler, "/V2", "probe.nsi")
	compile.Dir = dir
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("NSIS: %v %s", err, out)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app := exec.CommandContext(ctx, exe, "-test.run=^TestInstallerFixture$")
	app.Dir = dir
	app.Env = append(os.Environ(), "MANTICORE_FIXTURE_ID="+id)
	app.Stdout = os.Stdout
	app.Stderr = os.Stderr
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Wait() }()
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("fixture exited early: %v", err)
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	run := func() error {
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "probe.exe"), "/S")
		cmd.Dir = dir
		return cmd.Run()
	}
	if err := run(); err != nil {
		t.Fatalf("shutdown did not complete before upgrade: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil {
		t.Fatalf("no running instance: %v", err)
	}
	// A real file lock must block a silent upgrade without truncating the file.
	path := filepath.Join(dir, "wintun.dll")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = run()
	if closeErr := windows.CloseHandle(h); closeErr != nil {
		t.Fatal(closeErr)
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 2 {
		t.Fatalf("locked file should abort setup: %v", err)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("probe modified a file", err)
	}
}
