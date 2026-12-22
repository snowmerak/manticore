package routing

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type memoryRoutes map[netip.Addr]bool

func (d memoryRoutes) add(ip netip.Addr) error {
	if d[ip] {
		return errors.New("duplicate IP")
	}
	d[ip] = true
	return nil
}
func (d memoryRoutes) remove(ip netip.Addr) error {
	if !d[ip] {
		return errors.New("unknown IP")
	}
	delete(d, ip)
	return nil
}

func TestAliasLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	const original = "127.0.0.1 localhost\n192.168.0.9 localonly # owned elsewhere\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	n, err := newNetwork(netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	defer n.close()
	dev := memoryRoutes{}
	tab := table{path, dev, n, map[string]installed{}}
	check := func(ctx context.Context, name string) error {
		switch name {
		case "laptop", "occupied", "occupied-1055":
			return fmt.Errorf("%s %w", name, errNameTaken)
		case "unknown":
			return errors.New("lookup failed")
		}
		return ctx.Err()
	}
	apply := func(targets ...Target) []Report {
		t.Helper()
		r, err := tab.apply(t.Context(), targets, check, func() ([]netip.Prefix, error) { return nil, nil })
		if err != nil || len(r) != len(targets) {
			t.Fatal(err, r)
		}
		return r
	}
	laptop := Target{"laptop", "100.70.1.2", 1055}
	normal := Target{"studio", "100.70.1.3", 1055}
	occupied := Target{"occupied", "100.70.1.4", 1055}
	fileOnly := Target{"localonly", "100.70.1.5", 1055}
	batch := []Target{laptop, normal, occupied, fileOnly}
	reports := apply(batch...)
	for i, alias := range []string{"laptop-1055", "", "occupied-1055-2", "localonly-1055"} {
		r := reports[i]
		if r.Target != batch[i] || r.Alias != alias || r.Problem != "" || r.IP == "" {
			t.Fatal(r)
		}
	}
	if len(dev) != 4 {
		t.Fatal(dev)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), original) || !strings.Contains(string(data), "\tlaptop-1055\t") || strings.Contains(string(data), "\tlaptop\t") {
		t.Fatal(err, string(data))
	}
	// Adding a peer with the previous alias must never redirect that peer
	// to the old destination. Existing unrelated routes stay up.
	next := apply(append(batch, Target{"laptop-1055", "100.70.1.6", 1055})...)
	if next[0].Alias != "laptop-1055-2" || next[4].Alias != "" || next[4].Problem != "" || next[1] != reports[1] {
		t.Fatal(next)
	}
	if again := apply(laptop); again[0] != next[0] || len(dev) != 1 {
		t.Fatal(again, dev)
	}
	failed := apply(Target{"laptop", "laptop", 1055}, Target{"unknown", "100.70.1.7", 1055})
	for _, r := range failed {
		if r.Problem == "" || r.Alias != "" || r.IP != "" {
			t.Fatal(r)
		}
	}
	apply()
	data, err = os.ReadFile(path)
	if err != nil || string(data) != original || len(dev) != 0 {
		t.Fatal(err, string(data), dev)
	}
}

func TestAliasLimits(t *testing.T) {
	long := strings.Repeat("a", 47) + "-" + strings.Repeat("b", 15)
	if name := Alias(long, 65535, 8); !ValidName(name) {
		t.Fatal(name)
	}
	calls := 0
	p := namePool{check: func(context.Context, string) error { calls++; return errNameTaken }}
	r := Report{Target: Target{"wildcard", "100.70.1.2", 1055}}
	if err := p.fallback(t.Context(), &r, errNameTaken); err == nil || calls != 8 || r.Alias != "" {
		t.Fatal(err, calls, r)
	}
}
