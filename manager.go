package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/snowmerak/manticore/internal/nodestate"
	"github.com/snowmerak/manticore/internal/routing"
	"tailscale.com/client/local"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
)

const systemID = runtime.GOOS

type Profile struct {
	ID     string
	Label  string
	Port   int
	Paused bool
	Routes []string `json:",omitempty"`
}

type Device struct {
	Name, DNS, IP, OS string
	Online            bool
	Local             bool
	nodeID            tailcfg.StableNodeID
}

type Network struct {
	Profile
	State, Domain, SelfIP, Problem string
	CanLogin                       bool
	Devices                        []Device
	Links                          []Link
	selfID                         tailcfg.StableNodeID
}

type Manager struct {
	mu        sync.Mutex
	dir       string
	profiles  []Profile
	nodes     map[string]*node
	browse    func(string) error
	startup   loginRegistration
	system    local.Client
	closed    bool
	settings  Settings
	session   *routeSession
	runRoutes runner
	stopWatch context.CancelFunc
	watchDone chan struct{}
}

type node struct {
	srv      *tsnet.Server
	client   *local.Client
	stop     context.CancelFunc
	listener net.Listener
	problem  string
}

var validID = regexp.MustCompile("^[a-z2-7]{26}$")

func (m *Manager) load() error {
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return err
	}
	for path, dst := range map[string]any{"settings.json": &m.settings, "profiles.json": &m.profiles} {
		data, err := os.ReadFile(filepath.Join(m.dir, path))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, dst); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	ids, ports := map[string]bool{}, map[int]bool{}
	for _, p := range m.profiles {
		if !validID.MatchString(p.ID) || ids[p.ID] || ports[p.Port] || p.Port < 1024 || p.Port > 65535 {
			return errors.New("저장된 연결 정보를 확인해 주세요")
		}
		ids[p.ID], ports[p.Port] = true, true
		for _, name := range p.Routes {
			if !routing.ValidName(name) {
				return errors.New("저장된 기기 이름을 확인하세요")
			}
		}
	}
	for _, p := range m.profiles {
		m.start(p)
	}
	m.startWatch()
	return nil
}

func (m *Manager) writeJSON(filename string, next any) error {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(m.dir, filename)
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		return err
	}
	return nil
}

func (m *Manager) save(next []Profile) error {
	if err := m.writeJSON("profiles.json", next); err != nil {
		return err
	}
	m.profiles = next
	return nil
}

func (m *Manager) Add(label string, port int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	label = strings.TrimSpace(label)
	if m.closed || label == "" || utf8.RuneCountInString(label) > 40 || port < 1024 || port > 65535 {
		return "", errors.New("이름과 포트 번호를 확인해 주세요")
	}
	for _, p := range m.profiles {
		if strings.EqualFold(p.Label, label) || p.Port == port {
			return "", errors.New("이미 등록된 이름 또는 포트입니다")
		}
	}
	p := Profile{ID: strings.ToLower(rand.Text()), Label: label, Port: port}
	if err := m.save(append(slices.Clone(m.profiles), p)); err != nil {
		return "", err
	}
	m.start(p)
	return p.ID, nil
}

func (m *Manager) start(p Profile) {
	dir := filepath.Join(m.dir, "nodes", p.ID)
	if p.Paused {
		if err := nodestate.Migrate(dir, p.ID); err != nil {
			m.nodes[p.ID] = &node{problem: stateProblem()}
		}
		return
	}
	n := &node{}
	m.nodes[p.ID] = n
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p.Port})
	if err != nil {
		n.problem = fmt.Sprintf("포트 %d을 사용할 수 없습니다. 다른 앱에서 사용 중인지 확인하세요.", p.Port)
		if err := nodestate.Migrate(dir, p.ID); err != nil {
			n.problem += " " + stateProblem()
		}
		return
	}
	store, err := nodestate.Open(dir, p.ID)
	if err != nil {
		_ = ln.Close()
		n.problem = stateProblem()
		return
	}
	n.srv = &tsnet.Server{Dir: dir, Store: store, Hostname: "manticore-" + p.ID[:6], UserLogf: func(string, ...any) {}}
	n.client, err = n.srv.LocalClient()
	if err != nil {
		_ = ln.Close()
		n.problem = "Tailscale 시작 실패: " + err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.listener = ln
	n.stop = cancel
	go serveProxy(ctx, ln, n.client, n.srv.Dial)
}

func stateProblem() string {
	hint := "Windows 로그인 계정과 파일 권한을"
	if runtime.GOOS == "linux" {
		hint = "키링 잠금 해제와 libsecret-tools 설치 여부를"
	}
	return "인증 정보 보호에 실패했습니다. 기존 파일은 암호화되지 않았을 수 있습니다. " + hint + " 확인한 뒤 다시 연결해 주세요."
}

func (n *node) close() {
	if n.stop != nil {
		n.stop()
		_ = n.listener.Close()
	}
	if n.srv != nil {
		if err := n.srv.Close(); err != nil {
			log.Print(err)
		}
	}
}

func (m *Manager) Change(id, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := slices.Clone(m.profiles)
	i := slices.IndexFunc(next, func(p Profile) bool { return p.ID == id })
	if i < 0 || m.closed {
		return errors.New("추가한 Tailnet을 선택해 주세요")
	}
	switch action {
	case "pause", "connect":
		next[i].Paused = action == "pause"
	case "remove":
		next = slices.Delete(next, i, i+1)
	default:
		return errors.New("지원하지 않는 작업입니다")
	}
	if err := m.save(next); err != nil {
		return err
	}
	if n := m.nodes[id]; n != nil {
		n.close()
		delete(m.nodes, id)
	}
	if action == "connect" {
		m.start(next[i])
	}
	err := m.syncRoutes(false)
	if action == "remove" && validID.MatchString(id) {
		return errors.Join(err, nodestate.Remove(filepath.Join(m.dir, "nodes", id), id))
	}
	return err
}

func (m *Manager) shutdown() {
	m.mu.Lock()
	m.closed = true
	if m.stopWatch != nil {
		m.stopWatch()
	}
	if err := m.stopRoutes(); err != nil {
		log.Print(err)
	}
	var wg sync.WaitGroup
	for _, n := range m.nodes {
		wg.Go(n.close)
	}
	wg.Wait()
	clear(m.nodes)
	m.mu.Unlock()
	if m.watchDone != nil {
		<-m.watchDone
	}
}

func status(c *local.Client) (*ipnstate.Status, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	return c.Status(ctx)
}

func snapshot(p Profile, s *ipnstate.Status) Network {
	v := Network{Profile: p, State: s.BackendState, CanLogin: p.ID != systemID && s.AuthURL != ""}
	if s.CurrentTailnet != nil {
		v.Domain = s.CurrentTailnet.Name
		if p.ID == systemID && v.Domain != "" {
			v.Label = v.Domain
		}
	}
	if len(s.TailscaleIPs) > 0 {
		v.SelfIP = s.TailscaleIPs[0].String()
	}
	if s.Self != nil {
		v.selfID = s.Self.ID
	}
	if s.BackendState != "Running" {
		return v
	}
	for _, peer := range s.Peer {
		if peer == nil || len(peer.TailscaleIPs) == 0 {
			continue
		}
		dns := strings.TrimSuffix(peer.DNSName, ".")
		name, _, _ := strings.Cut(dns, ".")
		if name == "" {
			name = peer.HostName
		}
		ip := peer.TailscaleIPs[0].String()
		if name == "" {
			name = ip
		}
		v.Devices = append(v.Devices, Device{
			Name: name, DNS: dns, IP: ip, OS: peer.OS, Online: peer.Online, nodeID: peer.ID,
		})
	}
	slices.SortFunc(v.Devices, func(a, b Device) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return v
}

func (m *Manager) networks() []Network {
	profiles := append([]Profile{{ID: systemID, Label: "Tailscale"}}, m.profiles...)
	result := make([]Network, len(profiles))
	var wg sync.WaitGroup
	for i, p := range profiles {
		wg.Go(func() {
			view := Network{Profile: p, State: "Stopped"}
			defer func() { result[i] = view }()
			if p.Paused {
				if n := m.nodes[p.ID]; n != nil {
					view.Problem = n.problem
				}
				return
			}
			c := &m.system
			if p.ID != systemID {
				n := m.nodes[p.ID]
				if n == nil {
					return
				}
				if n.problem != "" {
					view.Problem = n.problem
					return
				}
				c = n.client
			}
			s, err := status(c)
			if err != nil {
				view.Problem = "연결 상태를 읽을 수 없습니다."
				return
			}
			view = snapshot(p, s)
		})
	}
	wg.Wait()
	// The official client and other tsnet profiles on this computer can
	// appear as peers. Names and IPs alone can overlap across tailnets.
	localIDs := make(map[tailcfg.StableNodeID]bool)
	for _, n := range result {
		if n.selfID != "" {
			localIDs[n.selfID] = true
		}
	}
	for _, n := range result {
		for i := range n.Devices {
			n.Devices[i].Local = localIDs[n.Devices[i].nodeID]
		}
	}
	return result
}

func (m *Manager) Networks() []Network {
	m.mu.Lock()
	defer m.mu.Unlock()
	nets := m.networks()
	if nets[0].Problem != "" {
		nets = nets[1:]
	}
	return m.withLinks(nets)
}

func (m *Manager) Login(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.nodes[id]
	if n == nil || n.client == nil {
		return errors.New("연결을 먼저 시작하세요")
	}
	s, err := status(n.client)
	if err != nil {
		return err
	}
	u, err := url.Parse(s.AuthURL)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != "login.tailscale.com" && u.Host != "controlplane.tailscale.com") {
		return errors.New("로그인 주소를 준비 중입니다. 잠시 후 다시 시도해 주세요")
	}
	return m.browse(u.String())
}
