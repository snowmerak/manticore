package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/unix"
)

type device struct {
	file *os.File
	name string
}

// The privileged helper uses fixed iproute2 paths and arguments only.
func ipCommand(args ...string) ([]byte, error) {
	path := "/usr/sbin/ip"
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		path = "/usr/bin/ip"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("ip: %w: %s", err, exit.Stderr)
		}
		return nil, err
	}
	return out, nil
}
func routePrefixes() ([]netip.Prefix, error) {
	data, err := ipCommand("-j", "-4", "route", "show", "table", "all")
	if err != nil {
		return nil, err
	}
	return parseRoutes(data)
}

func parseRoutes(data []byte) ([]netip.Prefix, error) {
	var routes []struct{ Dst string }
	if err := json.Unmarshal(data, &routes); err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, r := range routes {
		if r.Dst == "default" || r.Dst == "" {
			continue
		}
		p, err := netip.ParsePrefix(r.Dst)
		if err != nil {
			addr, err := netip.ParseAddr(r.Dst)
			if err != nil {
				return nil, err
			}
			p = netip.PrefixFrom(addr, 32)
		}
		out = append(out, p)
	}
	return out, nil
}

func (d device) add(ip netip.Addr) error {
	_, err := ipCommand("-4", "route", "add", ip.String()+"/32", "dev", d.name, "src", source.String())
	return err
}
func (d device) remove(ip netip.Addr) error {
	_, err := ipCommand("-4", "route", "del", ip.String()+"/32", "dev", d.name)
	return err
}
func relay(ctx context.Context, updates <-chan []Target, report func([]Report) error) error {
	routes, err := routePrefixes()
	if err != nil {
		return err
	}
	if conflicts(routes, source) {
		return errors.New("가상 IP가 기존 경로와 겹칩니다")
	}
	req, err := unix.NewIfreq("manticore%d")
	if err != nil {
		return err
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI | unix.IFF_TUN_EXCL)
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	if err = unix.IoctlIfreq(fd, unix.TUNSETIFF, req); err != nil {
		_ = unix.Close(fd)
		return err
	}
	f := os.NewFile(uintptr(fd), "/dev/net/tun")
	defer func() { _ = f.Close() }()
	d := device{f, req.Name()}
	if _, err = ipCommand("addr", "add", source.String()+"/32", "dev", d.name); err != nil {
		return err
	}
	if _, err = ipCommand("link", "set", "dev", d.name, "mtu", "1500", "up"); err != nil {
		return err
	}
	return routeLoop(ctx, updates, report, "/etc/hosts", d)
}

func (d device) receive(ctx context.Context, n *network) error {
	for ctx.Err() == nil {
		buf := make([]byte, 2048)
		if err := d.file.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
			return err
		}
		size, err := d.file.Read(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		if err != nil {
			return err
		}
		if size >= 20 && buf[0]>>4 == 4 && buf[9] == 6 {
			n.inject(buf[:size])
		}
	}
	return nil
}

func (d device) send(ctx context.Context, n *network) error {
	for {
		packet := n.link.ReadContext(ctx)
		if packet == nil {
			return nil
		}
		v := packet.ToView()
		packet.DecRef()
		_, err := d.file.Write(v.AsSlice())
		v.Release()
		if err != nil {
			return err
		}
	}
}
