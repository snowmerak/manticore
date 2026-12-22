package main

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/snowmerak/manticore/internal/routing"
)

type Link struct{ Name, Host, IP, Status, Problem string }

type runner func(context.Context, <-chan []routing.Target, func([]routing.Report)) error
type routeSession struct {
	// The manager lock guards desired. The helper can report or exit while
	// that lock is held, so its callbacks use the session lock only.
	desired []routing.Target
	updates chan []routing.Target
	cancel  context.CancelFunc
	done    chan struct{}
	mu      sync.Mutex
	results map[routing.Target]routing.Report
	problem string
}

func (m *Manager) RetryRoutes() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("앱이 종료 중입니다")
	}
	return m.syncRoutes(true)
}

// Discovery is owned by the Go process, independent of the webview's visibility.
func (m *Manager) startWatch() {
	m.watch(5 * time.Second)
}

func (m *Manager) watch(interval time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	m.stopWatch = cancel
	m.watchDone = make(chan struct{})
	go func() {
		defer close(m.watchDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		initial := true
		for {
			m.mu.Lock()
			if !m.closed && (initial || m.settings.AlwaysRoute) {
				if err := m.syncRoutes(false); err != nil {
					log.Print(err)
				}
			}
			m.mu.Unlock()
			initial = false
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func routeTargets(nets []Network, auto bool) []routing.Target {
	var list []routing.Target
	counts := map[string]int{}
	for _, n := range nets {
		if n.Paused || n.Problem != "" {
			continue
		}
		if n.ID == systemID || auto {
			if n.State != "Running" {
				continue
			}
			for _, d := range n.Devices {
				counts[strings.ToLower(d.Name)]++
			}
		}
	}
	for _, n := range nets {
		if n.ID == systemID || n.Paused || n.Problem != "" {
			continue
		}
		if !auto {
			for _, name := range n.Routes {
				list = append(list, routing.Target{Name: name, Host: name, Port: n.Port})
			}
			continue
		}
		if n.State != "Running" {
			continue
		}
		for _, d := range n.Devices {
			if d.Local {
				continue
			}
			name := strings.ToLower(d.Name)
			if !routing.ValidName(name) {
				name = fmt.Sprintf("node-%08x", crc32.ChecksumIEEE([]byte(d.IP)))
			}
			list = append(list, routing.Target{Name: name, Host: d.IP, Port: n.Port})
		}
	}
	// Status order varies when peers change online state. Do not restart routes
	// for those changes, and never pick a winner for duplicate short names.
	slices.SortFunc(list, func(a, b routing.Target) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.Host, b.Host)
	})
	used := map[string]bool{}
	for i, item := range list {
		name := item.Name
		if counts[name] > 1 || used[name] {
			name = routing.Alias(item.Name, item.Port, 1)
			for suffix := 2; used[name] || counts[name] > 0; suffix++ {
				name = routing.Alias(item.Name, item.Port, suffix)
			}
		}
		used[name] = true
		list[i].Name = name
	}
	return list
}

func (m *Manager) syncRoutes(retry bool) error {
	var nets []Network
	if m.settings.AlwaysRoute {
		nets = m.networks()
	} else {
		for _, p := range m.profiles {
			if n := m.nodes[p.ID]; n != nil && n.client != nil && n.problem == "" {
				nets = append(nets, Network{Profile: p})
			}
		}
	}
	return m.applyRoutes(routeTargets(nets, m.settings.AlwaysRoute), retry)
}

func (m *Manager) applyRoutes(targets []routing.Target, retry bool) error {
	// An empty discovery result should clear routes without requesting
	// elevation again when the next peer comes online.
	if len(targets) == 0 && (!m.settings.AlwaysRoute || m.session == nil) {
		return m.stopRoutes()
	}
	if retry && m.session != nil {
		select {
		case <-m.session.done:
			m.session = nil
		default:
		}
	}
	if m.session == nil {
		ctx, cancel := context.WithCancel(context.Background())
		s := &routeSession{cancel: cancel, updates: make(chan []routing.Target, 1), done: make(chan struct{})}
		m.session = s
		run := m.runRoutes
		if run == nil {
			run = routing.Run
		}
		go func() {
			defer close(s.done)
			err := run(ctx, s.updates, func(reports []routing.Report) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.results = map[routing.Target]routing.Report{}
				for _, r := range reports {
					s.results[r.Target] = r
				}
			})
			s.mu.Lock()
			defer s.mu.Unlock()
			if err != nil {
				s.problem = err.Error()
			} else if ctx.Err() == nil {
				s.problem = "라우팅 도우미가 종료되었습니다"
			}
		}()
	}
	s := m.session
	if !retry && slices.Equal(s.desired, targets) {
		return nil
	}
	s.desired = targets
	// A cancelled UAC prompt is never automatically retried by polling.
	select {
	case <-s.updates:
	default:
	}
	s.updates <- targets
	return nil
}

func (m *Manager) stopRoutes() error {
	s := m.session
	if s == nil {
		return nil
	}
	m.session = nil
	s.cancel()
	select {
	case <-s.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.problem != "" && len(s.results) > 0 {
			return fmt.Errorf("라우팅 정리를 확인하세요: %s", s.problem)
		}
	case <-time.After(13 * time.Second):
		return errors.New("라우팅 종료 확인 시간이 초과되었습니다")
	}
	return nil
}

func (m *Manager) withLinks(nets []Network) []Network {
	s := m.session
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	for i, n := range nets {
		if n.ID == systemID {
			continue
		}
		if n.Paused && !m.settings.AlwaysRoute {
			for _, name := range n.Routes {
				nets[i].Links = append(nets[i].Links, Link{Name: name, Status: "paused"})
			}
		}
		if s == nil {
			continue
		}
		for _, item := range s.desired {
			if item.Port != n.Port {
				continue
			}
			link := Link{Name: item.Name, Host: item.Host, Status: "starting"}
			if s.problem != "" {
				link.Status = "failed"
				link.Problem = s.problem
			} else if r, ok := s.results[item]; ok {
				if r.Alias != "" {
					link.Name = r.Alias
				}
				link.IP, link.Problem = r.IP, r.Problem
				link.Status = "active"
				if r.Problem != "" {
					link.Status = "failed"
				}
			}
			nets[i].Links = append(nets[i].Links, link)
		}
	}
	return nets
}

func (m *Manager) SetRoute(id, name string, enable bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.settings.AlwaysRoute {
		return errors.New("설정에서 전체 자동 라우팅을 먼저 꺼 주세요")
	}
	name = strings.ToLower(name)
	idx := slices.IndexFunc(m.profiles, func(p Profile) bool { return p.ID == id })
	if idx < 0 || m.closed || !routing.ValidName(name) {
		return errors.New("이 기기의 이름을 라우팅에 사용할 수 없습니다")
	}
	next := slices.Clone(m.profiles)
	p := &next[idx]
	current := slices.Contains(p.Routes, name)
	if enable {
		n := m.nodes[id]
		if n == nil || n.client == nil {
			return errors.New("먼저 Tailnet에 연결하세요")
		}
		for _, other := range m.profiles {
			if other.ID != id && slices.Contains(other.Routes, name) {
				return fmt.Errorf("%s에서 같은 이름을 사용 중입니다", other.Label)
			}
		}
		s, err := status(n.client)
		if err != nil {
			return err
		}
		matches := 0
		for _, d := range snapshot(*p, s).Devices {
			if d.DNS != "" && strings.EqualFold(d.Name, name) {
				matches++
			}
		}
		if matches != 1 {
			return errors.New("고유한 기기 이름을 확인하세요")
		}
		if current {
			return m.syncRoutes(true)
		}
		p.Routes = append(slices.Clone(p.Routes), name)
	} else {
		if !current {
			return nil
		}
		p.Routes = slices.DeleteFunc(slices.Clone(p.Routes), func(s string) bool { return s == name })
	}
	if err := m.save(next); err != nil {
		return err
	}
	return m.syncRoutes(false)
}
