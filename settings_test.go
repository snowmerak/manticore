package main

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowmerak/manticore/internal/routing"
	"tailscale.com/client/local"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
)

func TestAutomaticNames(t *testing.T) {
	nets := []Network{
		{Profile: Profile{ID: systemID}, State: "Running", Devices: []Device{{Name: "MacStudio"}, {Name: "macstudio-1055"}}},
		{Profile: Profile{ID: "a", Port: 1055}, State: "Running", Devices: []Device{{Name: "macstudio", IP: "100.70.2.3"}, {Name: "dev", IP: "100.70.2.4", Online: true}}},
		{Profile: Profile{ID: "b", Port: 1056}, State: "Running", Devices: []Device{{Name: "MACSTUDIO", IP: "100.70.2.3"}}},
		{Profile: Profile{ID: "c", Port: 1057, Paused: true}, State: "Running", Devices: []Device{{Name: "dev"}}},
		{Profile: Profile{ID: "d", Port: 1058}, State: "Starting", Devices: []Device{{Name: "other"}}},
	}
	want := []routing.Target{{Name: "macstudio-1055-2", Host: "100.70.2.3", Port: 1055}, {Name: "dev", Host: "100.70.2.4", Port: 1055}, {Name: "macstudio-1056", Host: "100.70.2.3", Port: 1056}}
	if got := routeTargets(nets, true); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	slices.Reverse(nets[1].Devices)
	if got := routeTargets(nets, true); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestLocalIdentitiesAndAliasDisplay(t *testing.T) {
	sameIP := []netip.Addr{netip.MustParseAddr("100.70.1.1")}
	peer := func(name, ip string) *ipnstate.PeerStatus {
		return &ipnstate.PeerStatus{DNSName: name + ".team.ts.net.", TailscaleIPs: []netip.Addr{netip.MustParseAddr(ip)}}
	}
	self := peer("local", "100.70.1.1")
	self.ID = "official"
	otherLocal := peer("local-profile", "100.70.1.2")
	otherLocal.ID = "second"
	remote := peer("local", "100.70.1.1")
	remote.ID = "different-node"
	added := ipnstate.Status{
		BackendState: "Running",
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			key.NewNode().Public(): self,
			key.NewNode().Public(): otherLocal,
			key.NewNode().Public(): peer("laptop", "100.70.1.3"),
		},
	}
	second := ipnstate.Status{BackendState: "Running", Self: otherLocal,
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{key.NewNode().Public(): remote},
	}
	m := &Manager{
		profiles: []Profile{{ID: "a", Port: 1055}, {ID: "b", Port: 1056}},
		nodes: map[string]*node{
			"a": {client: &local.Client{Transport: fakeStatus(added)}},
			"b": {client: &local.Client{Transport: fakeStatus(second)}},
		},
	}
	m.system.Transport = fakeStatus(ipnstate.Status{BackendState: "Running", Self: self, TailscaleIPs: sameIP})
	nets := m.networks()
	targets := routeTargets(nets, true)
	if len(targets) != 2 || targets[0].Name != "laptop" || targets[1].Host != "100.70.1.1" || targets[1].Port != 1056 {
		t.Fatalf("wrong automatic scope: %+v", targets)
	}
	for _, d := range nets[1].Devices {
		if d.Local != (d.Name != "laptop") {
			t.Fatal(d)
		}
	}
	if nets[2].Devices[0].Local {
		t.Fatal("matched a different node by address or name")
	}
	m.session = &routeSession{desired: targets, results: map[routing.Target]routing.Report{
		targets[0]: {Target: targets[0], Alias: "laptop-1055", IP: "198.19.1.2"},
	}}
	links := m.withLinks(nets)[1].Links
	if len(links) != 1 || links[0].Name != "laptop-1055" || links[0].Host != "100.70.1.3" || links[0].Status != "active" {
		t.Fatal(links)
	}
}

func TestAutomaticDiscovery(t *testing.T) {
	dir := t.TempDir()
	var starts atomic.Int32
	updates := make(chan []routing.Target, 10)
	m := &Manager{dir: dir, profiles: []Profile{{ID: "a", Port: 1055, Routes: []string{"manual"}}}, nodes: map[string]*node{}}
	m.system.Transport = fakeStatus(ipnstate.Status{BackendState: "Running"})
	m.runRoutes = func(ctx context.Context, in <-chan []routing.Target, report func([]routing.Report)) error {
		starts.Add(1)
		for {
			select {
			case <-ctx.Done():
				return nil
			case batch := <-in:
				var reports []routing.Report
				for _, item := range batch {
					reports = append(reports, routing.Report{Target: item, IP: "198.19.1.2"})
				}
				report(reports)
				select {
				case updates <- batch:
				case <-ctx.Done():
					return nil
				}
			}
		}
	}
	peers := func(names ...string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		s := ipnstate.Status{BackendState: "Running", Peer: map[key.NodePublic]*ipnstate.PeerStatus{}}
		for i, name := range names {
			s.Peer[key.NewNode().Public()] = &ipnstate.PeerStatus{DNSName: name + ".team.ts.net.", TailscaleIPs: []netip.Addr{netip.AddrFrom4([4]byte{100, 70, 1, byte(i + 1)})}}
		}
		m.nodes["a"] = &node{client: &local.Client{Transport: fakeStatus(s)}}
	}
	expect := func(names ...string) {
		t.Helper()
		select {
		case batch := <-updates:
			if len(batch) != len(names) {
				t.Fatalf("want %v, got %v", names, batch)
			}
			for i, name := range names {
				if batch[i].Name != name || batch[i].Port != 1055 {
					t.Fatal(batch)
				}
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no update for %v", names)
		}
	}
	checkSaved := func(want bool) {
		other := &Manager{dir: dir, runRoutes: m.runRoutes}
		other.system.Transport = fakeStatus(ipnstate.Status{})
		if err := other.load(); err != nil {
			t.Fatal(err)
		}
		defer other.shutdown()
		if other.GetSettings().AlwaysRoute != want {
			t.Fatal("preference lost")
		}
	}
	t.Cleanup(m.shutdown)
	peers("manual")
	if err := m.SetAlwaysRoute(true); err != nil {
		t.Fatal(err)
	}
	m.watch(10 * time.Millisecond)
	expect("manual")
	checkSaved(true)
	peers("manual", "new")
	expect("manual", "new")
	if links := m.Networks()[1].Links; len(links) != 2 || links[1].Status != "active" {
		t.Fatal(links)
	}
	peers()
	expect()
	peers("manual", "new")
	expect("manual", "new")
	if err := m.SetAlwaysRoute(false); err != nil {
		t.Fatal(err)
	}
	expect("manual")
	checkSaved(false)
	if starts.Load() != 1 {
		t.Fatalf("started helper %d times", starts.Load())
	}
	if err := m.SetRoute("a", "manual", false); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session != nil {
		t.Fatal("helper still running")
	}
}

func TestCancelledApprovalRequiresRetry(t *testing.T) {
	m := &Manager{settings: Settings{AlwaysRoute: true}, runRoutes: func(context.Context, <-chan []routing.Target, func([]routing.Report)) error {
		return errors.New("cancelled")
	}}
	defer m.shutdown()
	targets := []routing.Target{{Name: "studio", Host: "100.70.1.1", Port: 1055}}
	if err := m.applyRoutes(targets, false); err != nil {
		t.Fatal(err)
	}
	first := m.session
	<-first.done
	for _, batch := range [][]routing.Target{targets, nil, targets} {
		if err := m.applyRoutes(batch, false); err != nil || m.session != first {
			t.Fatal("retried elevation automatically", err)
		}
	}
	if err := m.applyRoutes(targets, true); err != nil || m.session == first {
		t.Fatal("retry failed", err)
	}
}
