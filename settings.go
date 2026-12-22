package main

import (
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type Settings struct{ AlwaysRoute bool }

type Preferences struct {
	AlwaysRoute       bool
	Platform, Version string
}

type loginRegistration interface {
	IsEnabled() (bool, error)
	EnableWithOptions(application.AutostartOptions) error
	Disable() error
}

func (m *Manager) GetSettings() Preferences {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Preferences{m.settings.AlwaysRoute, systemID, version}
}

// Read the OS registration only when the settings dialog opens. Do not
// recreate a registration the user removed outside Manticore.
func (m *Manager) StartAtLogin() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startup.IsEnabled()
}

func (m *Manager) setStartup(on bool) error {
	if !on {
		return m.startup.Disable()
	}
	return m.startup.EnableWithOptions(application.AutostartOptions{
		Identifier: appID,
		Arguments:  []string{loginFlag},
	})
}

type SettingsChange struct {
	AlwaysRoute  bool
	StartAtLogin *bool // omitted when unchanged or unavailable
}

func (m *Manager) SetAlwaysRoute(on bool) error {
	return m.SaveSettings(SettingsChange{AlwaysRoute: on})
}

func (m *Manager) SaveSettings(change SettingsChange) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("앱이 종료 중입니다")
	}
	var rollback func() error
	if target := change.StartAtLogin; target != nil {
		old, err := m.startup.IsEnabled()
		if err != nil {
			return fmt.Errorf("자동 실행 상태 확인 실패: %w", err)
		}
		if old != *target {
			if err := m.setStartup(*target); err != nil {
				return fmt.Errorf("자동 실행 설정 실패: %w", err)
			}
			rollback = func() error { return m.setStartup(old) }
		}
	}
	if m.settings.AlwaysRoute == change.AlwaysRoute {
		return nil
	}
	next := Settings{AlwaysRoute: change.AlwaysRoute}
	if err := m.writeJSON("settings.json", next); err != nil {
		if rollback != nil {
			return errors.Join(err, rollback())
		}
		return err
	}
	m.settings = next
	return m.syncRoutes(false)
}
