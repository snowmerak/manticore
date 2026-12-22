// Package routing maps Tailnet machines to virtual IPv4 addresses on a shared
// adapter. gVisor handles TCP without binding local sockets for each port.
package routing

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/proxy"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const nic = 1

// x/net's SOCKS wrapper only exposes net.Conn. Keep its underlying TCP
// connection for CloseWrite after the unbuffered SOCKS negotiation.
type socksEndpoint string

type socketDialer struct {
	net.Dialer
	socket net.Conn
}

func (d *socketDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := d.Dialer.DialContext(ctx, network, address)
	d.socket = c
	return c, err
}

func (s socksEndpoint) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	via := &socketDialer{}
	d, err := proxy.SOCKS5("tcp4", string(s), nil, via)
	if err != nil {
		return nil, err
	}
	if _, err = d.(proxy.ContextDialer).DialContext(ctx, network, address); err != nil {
		return nil, err
	}
	return via.socket, nil
}

type network struct {
	stack        *stack.Stack
	link         *channel.Endpoint
	destinations sync.Map // tcpip.Address -> endpoint
}

type endpoint struct {
	ctx    context.Context
	host   string
	dialer proxy.ContextDialer
}

func (n *network) addAddress(addr netip.Addr) error {
	a := tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: tcpip.AddrFrom4(addr.As4()).WithPrefix()}
	if e := n.stack.AddProtocolAddress(nic, a, stack.AddressProperties{}); e != nil {
		return fmt.Errorf("assign address: %s", e)
	}
	return nil
}

func (n *network) removeAddress(ip netip.Addr) {
	addr := tcpip.AddrFrom4(ip.As4())
	n.destinations.Delete(addr)
	n.stack.RemoveAddress(nic, addr)
}

func newNetwork(addr netip.Addr) (*network, error) {
	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol},
	})
	link := channel.New(512, 1500, "")
	if e := s.CreateNIC(nic, link); e != nil {
		s.Destroy()
		return nil, fmt.Errorf("create NIC: %s", e)
	}
	n := &network{stack: s, link: link}
	if addr.IsValid() {
		if err := n.addAddress(addr); err != nil {
			n.close()
			return nil, err
		}
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: nic}})
	return n, nil
}

func (n *network) close() { n.stack.Destroy(); n.link.Close() }
func (n *network) inject(data []byte) {
	packet := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(data)})
	n.link.InjectInbound(ipv4.ProtocolNumber, packet)
	packet.DecRef()
}

func (n *network) bind(ctx context.Context, ip netip.Addr, host string, dialer proxy.ContextDialer) {
	n.destinations.Store(tcpip.AddrFrom4(ip.As4()), endpoint{ctx, host, dialer})
}

func (n *network) forward(source netip.Addr) {
	local := tcpip.AddrFrom4(source.As4())
	f := tcp.NewForwarder(n.stack, 0, 256, func(r *tcp.ForwarderRequest) {
		id := r.ID()
		entry, found := n.destinations.Load(id.LocalAddress)
		if !found || id.RemoteAddress != local || id.LocalPort == 0 {
			r.Complete(true)
			return
		}
		dst := entry.(endpoint)
		dialCtx, cancel := context.WithTimeout(dst.ctx, 10*time.Second)
		remote, err := dst.dialer.DialContext(dialCtx, "tcp", net.JoinHostPort(dst.host, strconv.Itoa(int(id.LocalPort))))
		cancel()
		if err != nil {
			r.Complete(true)
			return
		}
		defer func() { _ = remote.Close() }()
		var wq waiter.Queue
		ep, e := r.CreateEndpoint(&wq)
		r.Complete(e != nil)
		if e != nil {
			return
		}
		client := gonet.NewTCPConn(&wq, ep)
		defer func() { _ = client.Close() }()
		bridge(dst.ctx, client, remote)
	})
	n.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, f.HandlePacket)
}

// Preserve half-closes and streaming responses. A cancellation or error must
// also release an idle reader in the other direction.
func bridge(ctx context.Context, a, b net.Conn) {
	closeBoth := func() { _ = a.Close(); _ = b.Close() }
	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()
	copyTo := func(dst, src net.Conn) {
		if _, err := io.Copy(dst, src); err == nil {
			if h, ok := dst.(interface{ CloseWrite() error }); ok && h.CloseWrite() == nil {
				return
			}
		}
		closeBoth()
	}
	done := make(chan struct{})
	go func() { defer close(done); copyTo(a, b) }()
	copyTo(b, a)
	<-done
}
