//go:build linux && !server

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Exercise the actual XDG registration without touching the desktop session.
func TestXDGStartup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	app := application.New(application.Options{Name: "Manticore"})
	m := &Manager{startup: app.Autostart}
	if err := m.SaveSettings(SettingsChange{StartAtLogin: new(true)}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "autostart", appID+".desktop")
	entry, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(entry), "--autostart") {
		t.Fatal(err, string(entry))
	}
	if on, err := m.StartAtLogin(); err != nil || !on {
		t.Fatal(on, err)
	}
	if err := m.SaveSettings(SettingsChange{StartAtLogin: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("startup entry remains", err)
	}
}
