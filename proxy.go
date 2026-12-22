package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"strings"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/net/socks5"
)

// Resolve names within the selected tailnet and never fall through to host DNS.
func destination(devices []Device, addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	host = strings.TrimSuffix(host, ".")
	var ip string
	for _, d := range devices {
		if host == d.IP {
			return net.JoinHostPort(d.IP, port), nil
		}
		if host != "" && d.DNS != "" && (strings.EqualFold(host, d.DNS) || strings.EqualFold(host, d.Name)) {
			if ip != "" && ip != d.IP {
				return "", errors.New("ambiguous device name")
			}
			ip = d.IP
		}
	}
	if ip == "" {
		return "", errors.New("unknown tailnet device")
	}
	return net.JoinHostPort(ip, port), nil
}

// Closing the server also closes accepted sockets waiting on a SOCKS handshake.
type guardedListener struct {
	*net.TCPListener
	ctx context.Context
}
type guardedConn struct {
	*net.TCPConn
	stop func() bool
}

func (c *guardedConn) Close() error { c.stop(); return c.TCPConn.Close() }

func (l guardedListener) Accept() (net.Conn, error) {
	c, err := l.AcceptTCP()
	if err != nil {
		return nil, err
	}
	return &guardedConn{c, context.AfterFunc(l.ctx, func() { _ = c.Close() })}, nil
}

func serveProxy(ctx context.Context, ln *net.TCPListener, client *local.Client, dial func(context.Context, string, string) (net.Conn, error)) {
	proxy := socks5.Server{Logf: func(string, ...any) {}, Dialer: func(request context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" || ctx.Err() != nil {
			return nil, net.ErrClosed
		}
		request, cancel := context.WithCancel(request)
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		s, err := client.Status(request)
		if err != nil {
			return nil, err
		}
		target, err := destination(snapshot(Profile{}, s).Devices, addr)
		if err != nil {
			return nil, err
		}
		return dial(request, network, target)
	}}
	if err := proxy.Serve(guardedListener{ln, ctx}); err != nil && !errors.Is(err, net.ErrClosed) {
		log.Print(err)
	}
}

// OpenSSH gets one short-lived loopback endpoint. Its HostKeyAlias is stable
// across launches, and distinct even if two tailnets use the same IP.
func relayOne(ln *net.TCPListener, upstream net.Conn) {
	defer func() { _ = upstream.Close() }()
	_ = ln.SetDeadline(time.Now().Add(15 * time.Second))
	downstream, err := ln.AcceptTCP()
	_ = ln.Close()
	if err != nil {
		return
	}
	defer func() { _ = downstream.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(upstream, downstream)
		_ = upstream.Close()
	}()
	_, _ = io.Copy(downstream, upstream)
	_ = downstream.Close()
	<-done
}
