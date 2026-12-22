package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

// A GUI process has no console. Leave STARTF_USESTDHANDLES unset so Windows
// supplies an interactive stdin and stdout for OpenSSH in the new console.
func launchConsole(binary string, args []string) error {
	path, err := windows.UTF16PtrFromString(binary)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{binary}, args...)))
	if err != nil {
		return err
	}
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(path, line, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &si, &pi); err != nil {
		return err
	}
	_ = windows.CloseHandle(pi.Thread)
	return windows.CloseHandle(pi.Process)
}

func browserPath() (string, error) {
	for _, browser := range []string{"Google/Chrome/Application/chrome.exe", "Microsoft/Edge/Application/msedge.exe"} {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			root := os.Getenv(env)
			if root == "" {
				continue
			}
			path := filepath.Join(root, browser)
			if _, err := os.Stat(path); err != nil {
				continue
			}
			return path, nil
		}
	}
	return "", errors.New("설치된 Chrome 또는 Edge를 찾을 수 없습니다")
}
