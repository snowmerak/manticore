package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/proxy"
	"tailscale.com/client/local"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
)

func TestProfileLifecycle(t *testing.T) {
	m := &Manager{dir: t.TempDir(), nodes: map[string]*node{}}
	// Simulate a conflict without starting an external node.
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	id, err := m.Add(" Lab ", port)
	if err != nil || !validID.MatchString(id) || m.nodes[id].problem == "" {
		t.Fatal("expected saved port conflict", id, err)
	}
	for _, tc := range []struct {
		label string
		port  int
	}{{"other", port}, {"lab", 1056}, {" ", 2023}, {"ok", 22}, {"ok", 65536}} {
		if _, err := m.Add(tc.label, tc.port); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
	if err := m.Change(systemID, "remove"); err == nil {
		t.Fatal("modified system profile")
	}
	if err := m.Change(id, "pause"); err != nil {
		t.Fatal(err)
	}
	other := &Manager{dir: m.dir, nodes: map[string]*node{}}
	if err := other.load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.shutdown)
	if len(other.nodes) != 0 || len(other.profiles) != 1 || !other.profiles[0].Paused {
		t.Fatal("pause lost")
	}
	if err := other.Change(id, "remove"); err != nil {
		t.Fatal(err)
	}
	if len(other.profiles) != 0 {
		t.Fatal("profile still present")
	}
}

func TestRejectUnsafeID(t *testing.T) {
	m := &Manager{dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(m.dir, "profiles.json"), []byte(`[{"ID":"../bad","Port":1234}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if m.load() == nil {
		t.Fatal("accepted unsafe state path")
	}
}

func TestStateFailureBlocksNode(t *testing.T) {
	for _, paused := range []bool{false, true} {
		m := &Manager{dir: t.TempDir(), nodes: map[string]*node{}}
		p := Profile{ID: strings.Repeat("a", 26), Paused: paused}
		dir := filepath.Join(m.dir, "nodes", p.ID)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "tailscaled.state")
		if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
			t.Fatal(err)
		}
		m.start(p)
		n := m.nodes[p.ID]
		if n == nil || n.problem == "" || n.client != nil || n.srv != nil || n.listener != nil {
			t.Fatal("state failure must block node startup and surface an error")
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "damaged" {
			t.Fatal("original state was lost")
		}
	}
}

func TestDestination(t *testing.T) {
	devices := []Device{{Name: "dev", DNS: "dev.one.ts.net", IP: "100.70.20.1"}, {Name: "dev", DNS: "dev.two.ts.net", IP: "100.70.20.2"}}
	for _, target := range []string{"dev:80", "example.com:443", "127.0.0.1:22", "100.70.20.3:22", "broken"} {
		if _, err := destination(devices, target); err == nil {
			t.Errorf("allowed %s", target)
		}
	}
	addr, err := destination(devices, "DEV.TWO.TS.NET.:443")
	if err != nil || addr != "100.70.20.2:443" {
		t.Fatal(addr, err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fakeStatus(s ipnstate.Status) transport {
	return func(r *http.Request) (*http.Response, error) {
		body, err := json.Marshal(s)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body)))}, err
	}
}

func TestLoginURL(t *testing.T) {
	for _, link := range []string{"https://login.tailscale.com/a/example", "http://login.tailscale.com/a/invalid", "https://login.tailscale.com@example.com/", "https://untrusted.invalid/"} {
		c := &local.Client{Transport: fakeStatus(ipnstate.Status{AuthURL: link})}
		opened := false
		m := &Manager{nodes: map[string]*node{"test": {client: c}}, browse: func(string) error { opened = true; return nil }}
		err := m.Login("test")
		if opened != (link == "https://login.tailscale.com/a/example") || opened != (err == nil) {
			t.Errorf("unexpected login result for %s", link)
		}
	}
}

func TestIsolatedSOCKS(t *testing.T) {
	// Two independent SOCKS endpoints with identical peer names and addresses.
	for _, network := range []string{"red", "blue"} {
		t.Run(network, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			client := &local.Client{Transport: fakeStatus(ipnstate.Status{BackendState: "Running", Peer: map[key.NodePublic]*ipnstate.PeerStatus{
				{}: {DNSName: "dev.team.ts.net.", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.70.20.1")}, Online: true},
			}})}
			server, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = server.Close() }()
			ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			go serveProxy(ctx, ln, client, func(ctx context.Context, protocol, addr string) (net.Conn, error) {
				if addr != "100.70.20.1:443" {
					return nil, fmt.Errorf("wrong target %s", addr)
				}
				return (&net.Dialer{}).DialContext(ctx, protocol, server.Addr().String())
			})
			go func() {
				c, err := server.Accept()
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				_, _ = io.WriteString(c, network)
			}()
			dialer, err := proxy.SOCKS5("tcp", ln.Addr().String(), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", "dev.team.ts.net:443")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			got, err := io.ReadAll(conn)
			if err != nil || string(got) != network {
				t.Fatalf("got %s: %v", got, err)
			}
		})
	}
}

func TestRelay(t *testing.T) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer func() { _ = b.Close() }()
	go relayOne(ln, a)
	downstream, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = downstream.Close() }()
	_ = downstream.SetDeadline(time.Now().Add(3 * time.Second))
	_ = b.SetDeadline(time.Now().Add(3 * time.Second))
	for _, pair := range [][2]net.Conn{{b, downstream}, {downstream, b}} {
		if _, err := io.WriteString(pair[0], "SSH"); err != nil {
			t.Fatal(err)
		}
		var buf [3]byte
		if _, err := io.ReadFull(pair[1], buf[:]); err != nil || string(buf[:]) != "SSH" {
			t.Fatal(err)
		}
	}
}
