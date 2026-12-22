package routing

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
)

// Run owns one elevation request and control connection per routing session.
// The helper authenticates itself before receiving the initial device list.
func Run(ctx context.Context, updates <-chan []Target, report func([]Report)) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	stopAccept := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stopAccept()
	nonce := rand.Text()
	args := windows.ComposeCommandLine([]string{HelperFlag, strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), nonce})
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	params, _ := windows.UTF16PtrFromString(args)
	if ctx.Err() != nil {
		return nil
	}
	if err = windows.ShellExecute(0, verb, file, params, nil, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("관리자 승인이 취소되었습니다")
		}
		return err
	}
	_ = ln.SetDeadline(time.Now().Add(30 * time.Second))
	conn, err := ln.AcceptTCP()
	if err != nil {
		return fmt.Errorf("라우팅 도우미 응답 없음: %w", err)
	}
	_ = ln.Close()
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	dec := json.NewDecoder(conn)
	var hello string
	if err = dec.Decode(&hello); err != nil || hello != nonce {
		return errors.New("라우팅 응답 확인 실패")
	}
	_ = conn.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer func() { _ = conn.CloseWrite(); _ = conn.SetReadDeadline(time.Now().Add(12 * time.Second)) }()
		enc := json.NewEncoder(conn)
		for {
			select {
			case <-ctx.Done():
				return
			case next := <-updates:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if enc.Encode(next) != nil {
					return
				}
			}
		}
	}()
	return readReports(dec, report)
}

// Helper never opens the GUI, reads a profile or spawns other programs.
func Helper(args []string) error {
	if len(args) != 2 || len(args[1]) != 26 {
		return errors.New("invalid route arguments")
	}
	control, err := strconv.ParseUint(args[0], 10, 16)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", control), 3*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	enc := json.NewEncoder(conn)
	if err = enc.Encode(args[1]); err != nil {
		return err
	}
	return serve(conn, enc)
}
