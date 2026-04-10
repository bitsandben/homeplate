package vpn

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	StatusDisconnected Status = "disconnected"
	StatusConnecting   Status = "connecting"
	StatusConnected    Status = "connected"
	StatusError        Status = "error"
)

type Manager struct {
	mu         sync.RWMutex
	status     Status
	configPath string
	logPath    string
	authPath   string
	proto      string
	cmd        *exec.Cmd
	iface      string
	onConnect  []func(interface{})
	onStop     []func()
}

func New() *Manager {
	return &Manager{status: StatusDisconnected}
}

func (m *Manager) OnConnect(fn func(interface{})) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onConnect = append(m.onConnect, fn)
}

func (m *Manager) OnConnectHTTP(fn func(*http.Client)) {
	m.OnConnect(func(v interface{}) {
		if c, ok := v.(*http.Client); ok {
			fn(c)
		}
	})
}

func (m *Manager) OnDisconnect(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStop = append(m.onStop, fn)
}

func (m *Manager) Load(dataDir string) error {
	path := dataDir + "/vpn.ovpn"
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	m.mu.Lock()
	m.configPath = path
	m.logPath = dataDir + "/vpn.log"
	m.authPath = dataDir + "/vpn-auth.txt"
	m.proto = DetectProtocol(content)
	m.mu.Unlock()
	return nil
}

func (m *Manager) SaveConfig(dataDir string, content []byte) (string, error) {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return "", err
	}
	path := dataDir + "/vpn.ovpn"
	if err := os.WriteFile(path, content, 0600); err != nil {
		return "", err
	}
	m.mu.Lock()
	m.configPath = path
	m.logPath = dataDir + "/vpn.log"
	m.authPath = dataDir + "/vpn-auth.txt"
	m.proto = DetectProtocol(content)
	m.mu.Unlock()
	return path, nil
}

func DetectProtocol(content []byte) string {
	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		line := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if strings.HasPrefix(line, "proto") {
			if strings.Contains(line, "tcp") {
				return "tcp"
			}
			return "udp"
		}
	}
	return "udp"
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.configPath == "" {
		m.mu.Unlock()
		return fmt.Errorf("no VPN config uploaded")
	}
	if m.status == StatusConnected || m.status == StatusConnecting {
		m.mu.Unlock()
		return fmt.Errorf("VPN already running")
	}
	m.status = StatusConnecting
	configPath := m.configPath
	logPath := m.logPath
	authPath := m.authPath
	m.mu.Unlock()

	args := []string{"--config", configPath}
	if logPath != "" {
		args = append(args, "--log", logPath)
	}
	if authPath != "" {
		if _, err := os.Stat(authPath); err == nil {
			args = append(args, "--auth-user-pass", authPath)
		}
	}
	cmd := exec.CommandContext(ctx, "openvpn", args...)
	m.mu.Lock()
	m.cmd = cmd
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		m.setStatus(StatusError)
		return fmt.Errorf("openvpn start: %w", err)
	}

	go m.waitForConnection(ctx)
	return nil
}

func (m *Manager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	m.cmd = nil
	m.iface = ""
	callbacks := append([]func(){}, m.onStop...)
	m.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
	}
	m.setStatus(StatusDisconnected)
	for _, fn := range callbacks {
		fn()
	}
	return nil
}

func (m *Manager) StatusValue() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Manager) HasConfig() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configPath != ""
}

func (m *Manager) Protocol() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.proto
}

func (m *Manager) InterfaceName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.iface
}

func (m *Manager) RecentLog(maxLines int) []string {
	m.mu.RLock()
	logPath := m.logPath
	m.mu.RUnlock()

	if logPath == "" {
		return nil
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		return nil
	}

	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lines = append(lines, line)
		}
	}

	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

func (m *Manager) SaveCredentials(dataDir, username, password string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}
	path := dataDir + "/vpn-auth.txt"
	content := username + "\n" + password + "\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		return err
	}
	m.mu.Lock()
	m.authPath = path
	m.mu.Unlock()
	return nil
}

func (m *Manager) HasCredentials() bool {
	m.mu.RLock()
	authPath := m.authPath
	m.mu.RUnlock()
	if authPath == "" {
		return false
	}
	_, err := os.Stat(authPath)
	return err == nil
}

func (m *Manager) setStatus(s Status) {
	m.mu.Lock()
	m.status = s
	m.mu.Unlock()
}

func (m *Manager) waitForConnection(ctx context.Context) {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		default:
		}
		iface, err := findTunInterface()
		if err == nil && iface != "" {
			m.mu.Lock()
			m.iface = iface
			m.status = StatusConnected
			callbacks := make([]func(interface{}), len(m.onConnect))
			copy(callbacks, m.onConnect)
			m.mu.Unlock()

			client := m.buildVPNClient(iface)
			for _, fn := range callbacks {
				fn(client)
			}
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	m.setStatus(StatusError)
}

func findTunInterface() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if strings.HasPrefix(iface.Name, "tun") || strings.HasPrefix(iface.Name, "utun") {
			return iface.Name, nil
		}
	}
	return "", fmt.Errorf("no tun interface found")
}

func (m *Manager) buildVPNClient(iface string) *http.Client {
	dialer := &net.Dialer{}
	if netIface, err := net.InterfaceByName(iface); err == nil {
		if addrs, err := netIface.Addrs(); err == nil && len(addrs) > 0 {
			if ip, _, err := net.ParseCIDR(addrs[0].String()); err == nil {
				dialer.LocalAddr = &net.TCPAddr{IP: ip}
			}
		}
	}
	return &http.Client{
		Transport: &http.Transport{DialContext: dialer.DialContext},
		Timeout:   30 * time.Second,
	}
}
