package routing

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"tailscale.com/net/socks5"
)

func TestHosts(t *testing.T) {
	_, dst := addresses("macstudio")
	file := filepath.Join(t.TempDir(), "hosts")
	original := "# test\r\n127.0.0.1 localhost\r\n"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := updateHosts(file, "macstudio", dst, true); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != original+hostsLine("macstudio", dst)+"\r\n" {
		t.Fatal(string(got), err)
	}
	if err = os.WriteFile(file, append(got, []byte("# new line\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if err = updateHosts(file, "macstudio", dst, false); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(file)
	if err != nil || string(got) != original+"# new line\n" {
		t.Fatal(string(got), err)
	}
	for _, bad := range []string{"wpad", "localhost", "127.0.0.1", "machine.example", "a\nb", "machine #", "-abc", "123", ""} {
		if _, err = editHosts(nil, bad, dst, true); err == nil {
			t.Errorf("allowed %q", bad)
		}
	}
	if _, err = editHosts([]byte("1.2.3.4 foo MACSTUDIO # existing\n"), "macstudio", dst, true); err == nil {
		t.Fatal("overwrote existing name")
	}
}

// Emulate the OS IPv4 peer at layer 3. This exercises the TCP handshake,
// destination translation, SOCKS connection, streaming and close path without
// opening an adapter or modifying system settings.
func testClient(t *testing.T, proxyAddress string) *http.Client {
	t.Helper()
	client, router := testAdapter(t)
	_, dst := addresses("macstudio")
	if err := router.addAddress(dst); err != nil {
		t.Fatal(err)
	}
	router.bind(t.Context(), dst, "macstudio", socksEndpoint(proxyAddress))
	return client
}

func testAdapter(t *testing.T) (*http.Client, *network) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	src := source
	peer, err := newNetwork(src)
	if err != nil {
		t.Fatal(err)
	}
	router, err := newNetwork(netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	router.forward(src)
	var wg sync.WaitGroup
	wire := func(from, to *network) {
		for {
			pkt := from.link.ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			to.inject(append([]byte(nil), v.AsSlice()...))
			v.Release()
			pkt.DecRef()
		}
	}
	wg.Go(func() { wire(peer, router) })
	wg.Go(func() { wire(router, peer) })
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, p, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return nil, err
		}
		_, dst := addresses(host)
		return gonet.DialContextTCP(ctx, peer.stack, tcpip.FullAddress{NIC: nic, Addr: tcpip.AddrFrom4(dst.As4()), Port: uint16(port)}, ipv4.ProtocolNumber)
	}}
	t.Cleanup(func() { tr.CloseIdleConnections(); cancel(); wg.Wait(); peer.close(); router.close() })
	return &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, router
}

func TestSharedAdapter(t *testing.T) {
	client, router := testAdapter(t)
	check := func(name string) {
		t.Helper()
		res, err := client.Get("http://" + name + ":13131/")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || string(body) != name {
			t.Fatal(name, string(body), err)
		}
	}
	for _, name := range []string{"dev-1055", "dev-1056"} {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		backend, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, name) }), ReadHeaderTimeout: time.Second}
		go func() { _ = server.Serve(backend) }()
		t.Cleanup(func() { _ = server.Close() })
		s := socks5.Server{Dialer: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != "100.70.1.1:13131" {
				return nil, fmt.Errorf("wrong target %s", addr)
			}
			return (&net.Dialer{}).DialContext(ctx, network, backend.Addr().String())
		}}
		go func() { _ = s.Serve(ln) }()
		_, ip := addresses(name)
		if err := router.addAddress(ip); err != nil {
			t.Fatal(err)
		}
		router.bind(t.Context(), ip, "100.70.1.1", socksEndpoint(ln.Addr().String()))
		check(name)
	}
	check("dev-1055")
	_, ip := addresses("dev-1055")
	router.removeAddress(ip)
	check("dev-1056")
}

func TestNewPortsWithoutReconfiguration(t *testing.T) {
	listen := func() net.Listener {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	var targets sync.Map
	s := socks5.Server{Dialer: func(ctx context.Context, network, addr string) (net.Conn, error) {
		dest, ok := targets.Load(addr)
		if !ok {
			return nil, fmt.Errorf("unregistered server %q", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, dest.(string))
	}}
	ln := listen()
	go func() { _ = s.Serve(ln) }()
	client := testClient(t, ln.Addr().String())
	for _, port := range []string{"1234", "13131"} {
		backend := listen()
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != "macstudio:"+port {
				http.Error(w, "host", 400)
				return
			}
			_, _ = io.WriteString(w, "start/")
			w.(http.Flusher).Flush()
			_, _ = io.WriteString(w, strings.Repeat(port, 65536))
		}), ReadHeaderTimeout: time.Second}
		go func() { _ = server.Serve(backend) }()
		t.Cleanup(func() { _ = server.Close() })
		targets.Store("macstudio:"+port, backend.Addr().String())
		res, err := client.Get("http://macstudio:" + port + "/")
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || string(data) != "start/"+strings.Repeat(port, 65536) {
			t.Fatalf("%s length=%d error=%v", port, len(data), err)
		}
	}
}

// Optional, read-only check against an already running instance.
func TestExistingLMStudio(t *testing.T) {
	if os.Getenv("MANTICORE_TEST_LMS") != "1" {
		t.Skip("opt-in only")
	}
	res, err := testClient(t, "127.0.0.1:1055").Get("http://macstudio:1234/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	t.Log(res.Status)
}

func TestAddressSpace(t *testing.T) {
	src, dst := addresses("macstudio")
	if src == dst || !netip.MustParsePrefix("198.19.0.0/16").Contains(dst) {
		t.Fatal(src, dst)
	}
}
