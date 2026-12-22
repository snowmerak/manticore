package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

var username = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,63}$")

func (m *Manager) target(id, ip string, port int) (Network, Device, error) {
	if port < 1 || port > 65535 {
		return Network{}, Device{}, errors.New("포트는 1~65535 사이로 입력하세요")
	}
	for _, v := range m.networks() {
		if v.ID != id {
			continue
		}
		for _, d := range v.Devices {
			if d.IP == ip {
				return v, d, nil
			}
		}
	}
	return Network{}, Device{}, errors.New("기기를 찾을 수 없습니다. 연결을 확인하세요")
}

func launch(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (m *Manager) SSH(id, ip, user string, port int) error {
	if !username.MatchString(user) {
		return errors.New("SSH 사용자 이름을 확인하세요")
	}
	m.mu.Lock()
	_, _, err := m.target(id, ip, port)
	n := m.nodes[id]
	m.mu.Unlock()
	if err != nil {
		return err
	}
	binary, err := exec.LookPath("ssh")
	if err != nil {
		return errors.New("먼저 OpenSSH 클라이언트를 설치하세요")
	}
	args := []string{"-p", strconv.Itoa(port), user + "@" + ip}
	var ln *net.TCPListener
	var upstream net.Conn
	if id != systemID {
		if n == nil {
			return net.ErrClosed
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		upstream, err = n.srv.Dial(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			return fmt.Errorf("SSH 서버에 연결할 수 없습니다: %w", err)
		}
		ln, err = net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			_ = upstream.Close()
			return err
		}
		alias := fmt.Sprintf("manticore-%s-%s-%d", id, ip, port)
		args = []string{"-o", "HostKeyAlias=" + alias, "-p", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), user + "@127.0.0.1"}
	}
	err = launchConsole(binary, args)
	if ln != nil {
		if err != nil {
			_ = ln.Close()
			_ = upstream.Close()
		} else {
			go relayOne(ln, upstream)
		}
	}
	return err
}

func (m *Manager) Web(id, ip string, port int, secure, useDNS bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, d, err := m.target(id, ip, port)
	if err != nil {
		return err
	}
	scheme := "http"
	if secure {
		scheme = "https"
	}
	host := ip
	if useDNS {
		if d.DNS == "" {
			return errors.New("이 기기에는 DNS 이름이 없습니다")
		}
		host = d.DNS
	}
	address := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
	if id == systemID {
		return m.browse(address)
	}
	binary, err := browserPath()
	if err != nil {
		return err
	}
	return launch(exec.Command(binary, "--user-data-dir="+filepath.Join(m.dir, "browser", id),
		"--proxy-server=socks5://127.0.0.1:"+strconv.Itoa(v.Port), "--no-first-run", "--no-default-browser-check", "--new-window", address))
}
