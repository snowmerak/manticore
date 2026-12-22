package routing

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wintun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

type device struct {
	luid    winipcfg.LUID
	session wintun.Session
}

func (d device) add(ip netip.Addr) error {
	return d.luid.AddRoute(netip.PrefixFrom(ip, 32), netip.IPv4Unspecified(), 0)
}
func (d device) remove(ip netip.Addr) error {
	return d.luid.DeleteRoute(netip.PrefixFrom(ip, 32), netip.IPv4Unspecified())
}
func routePrefixes() ([]netip.Prefix, error) {
	routes, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, r := range routes {
		out = append(out, r.DestinationPrefix.Prefix())
	}
	return out, nil
}

// Installers ship the official signed Wintun 0.14.1 next to the application.
// A standalone development build can still use the system Tailscale copy.
func driverPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(exe), "wintun.dll")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
		if err != nil {
			return "", err
		}
		return filepath.Join(pf, "Tailscale", "wintun.dll"), nil
	}
	if err != nil {
		return "", err
	}
	want := map[string]string{"arm64": "f7ba89005544be9d85231a9e0d5f23b2d15b3311667e2dad0debd344918a3f80", "amd64": "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce"}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want[runtime.GOARCH] {
		return "", errors.New("설치된 Wintun DLL 검증 실패")
	}
	return path, nil
}
func prepare() (*wintun.Adapter, error) {
	routes, err := routePrefixes()
	if err != nil {
		return nil, err
	}
	if conflicts(routes, source) {
		return nil, errors.New("가상 IP가 기존 경로와 겹칩니다")
	}
	dll, err := driverPath()
	if err != nil {
		return nil, err
	}
	if _, err = windows.LoadLibraryEx(dll, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		return nil, fmt.Errorf("드라이버 Wintun 로드 실패: %w", err)
	}
	guid := windows.GUID{Data1: 0x534d4352, Data2: 0x4181, Data3: 0x4681, Data4: [8]byte{0xb2, 0x21, 0x36, 0x4a, 0xa9, 0xd1, 0, 0}}
	adapter, err := wintun.CreateAdapter("Manticore", "Wintun", &guid)
	if err != nil {
		return nil, err
	}
	if err = winipcfg.LUID(adapter.LUID()).AddIPAddress(netip.PrefixFrom(source, 32)); err != nil {
		_ = adapter.Close()
		return nil, err
	}
	return adapter, nil
}

func relay(ctx context.Context, updates <-chan []Target, report func([]Report) error) (result error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("가상 어댑터에는 관리자 승인이 필요합니다")
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	adapter, err := prepare()
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, adapter.Close()) }()
	session, err := adapter.StartSession(8 << 20)
	if err != nil {
		return err
	}
	defer session.End()
	return routeLoop(ctx, updates, report, filepath.Join(sys, "drivers", "etc", "hosts"), device{winipcfg.LUID(adapter.LUID()), session})
}

func (d device) receive(ctx context.Context, n *network) error {
	s := d.session
	event := s.ReadWaitEvent()
	for ctx.Err() == nil {
		data, err := s.ReceivePacket()
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			if _, e := windows.WaitForSingleObject(event, 250); e != nil {
				return e
			}
			continue
		}
		if err != nil {
			return err
		}
		// gVisor may retain the packet past the current read.
		if len(data) >= 20 && data[0]>>4 == 4 && data[9] == 6 {
			n.inject(slices.Clone(data))
		}
		s.ReleaseReceivePacket(data)
	}
	return nil
}

func (d device) send(ctx context.Context, n *network) error {
	s := d.session
	for {
		packet := n.link.ReadContext(ctx)
		if packet == nil {
			return nil
		}
		view := packet.ToView()
		packet.DecRef()
		data, err := s.AllocateSendPacket(view.Size())
		if err == nil {
			copy(data, view.AsSlice())
			s.SendPacket(data)
		}
		view.Release()
		if err != nil && !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			return err
		}
	}
}
