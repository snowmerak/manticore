package routing

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"
)

var source = netip.MustParseAddr("198.19.0.1")

func addresses(name string) (netip.Addr, netip.Addr) {
	h := crc32.ChecksumIEEE([]byte(name))
	return source, netip.AddrFrom4([4]byte{198, 19, byte(h >> 8), byte(h)&0xfc | 2})
}

func conflicts(routes []netip.Prefix, ip netip.Addr) bool {
	return slices.ContainsFunc(routes, func(p netip.Prefix) bool { return p.Bits() > 0 && p.Contains(ip) })
}

type installed struct {
	target Target
	name   string
	ip     netip.Addr
	cancel context.CancelFunc
}
type routeDevice interface {
	add(netip.Addr) error
	remove(netip.Addr) error
}

type table struct {
	path   string
	dev    routeDevice
	net    *network
	active map[string]installed // indexed by the original request name
}

func (t *table) remove(name string) error {
	item := t.active[name]
	item.cancel()
	t.net.removeAddress(item.ip)
	delete(t.active, name)
	err := updateHosts(t.path, item.name, item.ip, false)
	return errors.Join(err, t.dev.remove(item.ip))
}

func checkName(ctx context.Context, name string) error {
	_, ip := addresses(name)
	lookup, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(lookup, "ip", name)
	if err != nil {
		var de *net.DNSError
		if !errors.As(err, &de) || !de.IsNotFound {
			return fmt.Errorf("이름 충돌 확인 실패: %w", err)
		}
	} else if len(ips) > 0 && (len(ips) != 1 || ips[0].Unmap() != ip) {
		return fmt.Errorf("%s %w", name, errNameTaken)
	}
	return ctx.Err()
}

func (t *table) install(ctx context.Context, item Target, name string, ip netip.Addr) error {
	if err := t.dev.add(ip); err != nil {
		return err
	}
	if err := t.net.addAddress(ip); err != nil {
		_ = t.dev.remove(ip)
		return err
	}
	if err := updateHosts(t.path, name, ip, true); err != nil {
		t.net.removeAddress(ip)
		_ = t.dev.remove(ip)
		return err
	}
	child, cancel := context.WithCancel(ctx)
	t.net.bind(child, ip, item.Host, socksEndpoint(net.JoinHostPort("127.0.0.1", strconv.Itoa(item.Port))))
	t.active[item.Name] = installed{item, name, ip, cancel}
	return nil
}

func validTarget(item Target) bool {
	if !ValidName(item.Name) || item.Port < 1024 || item.Port > 65535 {
		return false
	}
	if item.Host == item.Name {
		return true
	}
	ip, err := netip.ParseAddr(item.Host)
	return err == nil && ip.Zone() == "" && (netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("fd7a:115c:a1e0::/48").Contains(ip))
}

// Automatic targets use an overlay IP, so changing the local alias never
// changes the destination. Manual targets retain their exact requested name.
type namePool struct {
	reserved sync.Map
	check    func(context.Context, string) error
}

func (p *namePool) fallback(ctx context.Context, r *Report, err error) error {
	if r.Host == r.Name || !errors.Is(err, errNameTaken) {
		return err
	}
	// Skip names reserved by other peers without spending a DNS lookup.
	// Bound the number of actual queries even on wildcard DNS networks.
	for suffix, probes := 1, 0; probes < 8; suffix++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := Alias(r.Name, r.Port, suffix)
		if _, taken := p.reserved.LoadOrStore(name, true); taken {
			continue
		}
		probes++
		err = p.check(ctx, name)
		if err == nil {
			r.Alias = name
			return nil
		}
		if !errors.Is(err, errNameTaken) {
			return err
		}
	}
	return fmt.Errorf("%s에 사용할 수 있는 별칭이 없습니다", r.Name)
}

// DNS checks run in parallel, while route and hosts writes are serialized.
func (t *table) apply(ctx context.Context, targets []Target, check func(context.Context, string) error, prefixes func() ([]netip.Prefix, error)) ([]Report, error) {
	want := make(map[string]Target, len(targets))
	pool := namePool{check: check}
	for _, item := range targets {
		if !validTarget(item) {
			continue
		}
		if want[item.Name].Name != "" {
			return nil, errors.New("중복된 라우팅 요청")
		}
		want[item.Name] = item
		pool.reserved.Store(item.Name, true)
	}
	for name, old := range t.active {
		// A newly discovered real name takes precedence over an alias.
		if want[name] != old.target || (old.name != name && want[old.name].Name != "") {
			if err := t.remove(name); err != nil {
				return nil, err
			}
		} else {
			pool.reserved.Store(old.name, true)
		}
	}
	reports := make([]Report, len(targets))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 12)
	for i, item := range targets {
		reports[i].Target = item
		if !validTarget(item) {
			reports[i].Problem = "지원하지 않는 기기 이름 또는 주소입니다"
			continue
		}
		if prev, ok := t.active[item.Name]; ok {
			if prev.name != item.Name {
				reports[i].Alias = prev.name
			}
			reports[i].IP = prev.ip.String()
			continue
		}
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			if err := pool.fallback(ctx, &reports[i], check(ctx, item.Name)); err != nil {
				reports[i].Problem = err.Error()
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, nil
	}
	routes, err := prefixes()
	if err != nil {
		return nil, err
	}
	used := map[netip.Addr]bool{}
	for _, v := range t.active {
		used[v.ip] = true
	}
	for i, r := range reports {
		if ctx.Err() != nil {
			break
		}
		if r.IP != "" || r.Problem != "" {
			continue
		}
		for attempt := 0; ; attempt++ {
			name := reports[i].Alias
			if name == "" {
				name = r.Name
			}
			_, ip := addresses(name)
			for used[ip] {
				ip = ip.Next()
			}
			if !netip.MustParsePrefix("198.19.0.0/16").Contains(ip) || conflicts(routes, ip) {
				reports[i].Problem = "가상 IP가 기존 경로와 겹칩니다"
				break
			}
			if err := t.install(ctx, r.Target, name, ip); err != nil {
				// Another program may claim a hosts entry between lookup and write.
				if attempt < 8 && errors.Is(err, errNameTaken) {
					err = pool.fallback(ctx, &reports[i], err)
					if err == nil {
						continue
					}
				}
				reports[i].Problem = err.Error()
				break
			}
			used[ip] = true
			reports[i].IP = ip.String()
			break
		}
	}
	return reports, nil
}

func routeLoop(ctx context.Context, updates <-chan []Target, report func([]Report) error, hosts string, dev device) (result error) {
	network, err := newNetwork(netip.Addr{})
	if err != nil {
		return err
	}
	defer network.close()
	ctx, stop := context.WithCancel(ctx)
	t := table{hosts, dev, network, map[string]installed{}}
	network.forward(source)
	finished := make(chan error, 2)
	go func() { defer stop(); finished <- dev.send(ctx, network) }()
	go func() { defer stop(); finished <- dev.receive(ctx, network) }()
	defer func() {
		stop()
		result = errors.Join(result, <-finished, <-finished)
		for name := range t.active {
			result = errors.Join(result, t.remove(name))
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case next := <-updates:
			reports, err := t.apply(ctx, next, checkName, routePrefixes)
			if err != nil {
				return err
			}
			if ctx.Err() == nil {
				if err = report(reports); err != nil {
					return err
				}
			}
		}
	}
}
