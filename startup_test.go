package main

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeLogin struct {
	enabled bool
	options application.AutostartOptions
	writes  int
	failure error
}

func (s *fakeLogin) IsEnabled() (bool, error) { return s.enabled, nil }
func (s *fakeLogin) EnableWithOptions(opts application.AutostartOptions) error {
	if s.failure != nil {
		return s.failure
	}
	s.writes++
	s.enabled = true
	s.options = opts
	return nil
}
func (s *fakeLogin) Disable() error {
	if s.failure != nil {
		return s.failure
	}
	s.writes++
	s.enabled = false
	return nil
}

func TestLoginLaunch(t *testing.T) {
	fake := &fakeLogin{}
	m := &Manager{startup: fake, settings: Settings{AlwaysRoute: true}}
	if on, err := m.StartAtLogin(); err != nil || on {
		t.Fatal(on, err)
	}
	change := SettingsChange{AlwaysRoute: true, StartAtLogin: new(true)}
	for range 2 {
		if err := m.SaveSettings(change); err != nil {
			t.Fatal(err)
		}
	}
	if fake.writes != 1 || fake.options.Identifier != appID || !slices.Equal(fake.options.Arguments, []string{"--autostart"}) {
		t.Fatal(fake)
	}
	if !launchedAtLogin(append([]string{"Manticore"}, fake.options.Arguments...)) || launchedAtLogin([]string{"Manticore"}) || launchedAtLogin([]string{"Manticore", "--version"}) {
		t.Fatal("incorrect tray launch")
	}
	if on, err := m.StartAtLogin(); err != nil || !on {
		t.Fatal(on, err)
	}
	if err := m.SaveSettings(SettingsChange{AlwaysRoute: true}); err != nil || !fake.enabled {
		t.Fatal("unrelated save changed startup", err)
	}
	change.StartAtLogin = new(false)
	if err := m.SaveSettings(change); err != nil || fake.enabled || !m.GetSettings().AlwaysRoute {
		t.Fatal(fake, err)
	}
}

func TestLoginSaveFailure(t *testing.T) {
	denied := errors.New("startup registration denied")
	fake := &fakeLogin{failure: denied}
	m := &Manager{startup: fake, dir: filepath.Join(t.TempDir(), "missing")}
	next := SettingsChange{AlwaysRoute: true, StartAtLogin: new(true)}
	if err := m.SaveSettings(next); !errors.Is(err, denied) || m.GetSettings().AlwaysRoute {
		t.Fatal(err)
	}
	fake.failure = nil
	if err := m.SaveSettings(next); err == nil || fake.enabled || fake.writes != 2 || m.GetSettings().AlwaysRoute {
		t.Fatal("expected rollback", err, fake)
	}
	m.closed = true
	if err := m.SaveSettings(next); err == nil || fake.writes != 2 {
		t.Fatal("changed login during shutdown")
	}
}
