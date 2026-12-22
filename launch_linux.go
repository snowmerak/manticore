package main

import (
	"errors"
	"os/exec"
)

func launchConsole(binary string, args []string) error {
	terminal, err := exec.LookPath("x-terminal-emulator")
	if err != nil {
		return errors.New("x-terminal-emulator를 설치하세요")
	}
	return launch(exec.Command(terminal, append([]string{"-e", binary}, args...)...))
}

func browserPath() (string, error) {
	for _, browser := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
		if path, err := exec.LookPath(browser); err == nil {
			return path, nil
		}
	}
	return "", errors.New("설치된 Chrome, Chromium 또는 Edge를 찾을 수 없습니다")
}
