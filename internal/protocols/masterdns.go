package protocols

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"nexvpn/internal/config"
	"nexvpn/internal/sysproc"
)

// MasterDNSConfig is the profile JSON stored for a MasterDnsVPN tunnel.
//
// MasterDnsVPN is an ARQ-based DNS tunnel: it can carry SOCKS5 traffic over
// ordinary DNS queries, including through networks where only port 53 works.
type MasterDNSConfig struct {
	Domain           string   `json:"domain"`
	EncryptionMethod int      `json:"encryption_method"`
	EncryptionKey    string   `json:"encryption_key"`
	Resolvers        []string `json:"resolvers,omitempty"`
}

const (
	masterDNSSocksPort = 10808
	masterDNSHTTPPort  = 10809
)

// MasterDNSAdapter runs the masterdnsvpn-client binary behind the same
// SOCKS5/HTTP proxy pair the engine probes for every proxy core.
type MasterDNSAdapter struct {
	mu            sync.RWMutex
	cmd           *exec.Cmd
	running       bool
	logger        LoggerFunc
	onExit        OnExitFunc
	bridge        net.Listener
	configPath    string
	resolversPath string
}

func NewMasterDNSAdapter() *MasterDNSAdapter {
	return &MasterDNSAdapter{}
}

func (m *MasterDNSAdapter) Name() config.Protocol {
	return config.ProtocolMasterDNS
}

func (m *MasterDNSAdapter) SetLogger(fn LoggerFunc) {
	m.mu.Lock()
	m.logger = fn
	m.mu.Unlock()
}

func (m *MasterDNSAdapter) SetOnExit(fn OnExitFunc) {
	m.mu.Lock()
	m.onExit = fn
	m.mu.Unlock()
}

func (m *MasterDNSAdapter) log(level, msg string) {
	m.mu.RLock()
	logger := m.logger
	m.mu.RUnlock()
	if logger != nil {
		logger(level, msg, "masterdns")
	}
}

func (m *MasterDNSAdapter) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

func (m *MasterDNSAdapter) GetStats() (int64, int64, error) {
	return 0, 0, nil
}

// parseMasterDNSConfig decodes and validates a MasterDnsVPN profile.
func parseMasterDNSConfig(configContent string) (MasterDNSConfig, error) {
	var cfg MasterDNSConfig
	if strings.TrimSpace(configContent) == "" {
		return cfg, fmt.Errorf("masterdns profile is missing its domain and encryption settings")
	}
	if err := json.Unmarshal([]byte(configContent), &cfg); err != nil {
		return cfg, fmt.Errorf("invalid masterdns profile: %w", err)
	}
	cfg.Domain = strings.ToLower(strings.TrimSpace(cfg.Domain))
	if cfg.Domain == "" {
		return cfg, fmt.Errorf("masterdns profile has no tunnel domain")
	}
	if cfg.EncryptionMethod < 0 || cfg.EncryptionMethod > 5 {
		return cfg, fmt.Errorf("masterdns encryption method must be between 0 and 5")
	}
	if cfg.EncryptionMethod != 0 && strings.TrimSpace(cfg.EncryptionKey) == "" {
		return cfg, fmt.Errorf("masterdns encryption key is required for the selected encryption method")
	}
	cleaned := make([]string, 0, len(cfg.Resolvers))
	for _, r := range cfg.Resolvers {
		if r = strings.TrimSpace(r); r != "" {
			if !strings.Contains(r, ":") {
				r += ":53"
			}
			cleaned = append(cleaned, r)
		}
	}
	if len(cleaned) == 0 {
		cleaned = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}
	cfg.Resolvers = cleaned
	return cfg, nil
}

// masterDNSClientConfig is the uppercase JSON schema the upstream client
// actually reads. Keeping it separate from MasterDNSConfig prevents our
// profile shape from leaking into the upstream format.
func masterDNSClientConfig(cfg MasterDNSConfig, resolversPath string) map[string]interface{} {
	return map[string]interface{}{
		"PROTOCOL_TYPE":          "SOCKS5",
		"LISTEN_IP":              "127.0.0.1",
		"LISTEN_PORT":            masterDNSSocksPort,
		"DOMAINS":                []string{cfg.Domain},
		"DATA_ENCRYPTION_METHOD": cfg.EncryptionMethod,
		"ENCRYPTION_KEY":         cfg.EncryptionKey,
		"LOCAL_DNS_ENABLED":      false,
		"RESOLVERS_FILE_PATH":    resolversPath,
		"LOG_LEVEL":              "INFO",
	}
}

func masterDNSClientArgs(configPath, resolversPath string) []string {
	return []string{"-json", configPath, "-resolvers", resolversPath}
}

// Start launches masterdnsvpn-client and the local HTTP->SOCKS bridge.
func (m *MasterDNSAdapter) Start(ctx context.Context, configContent string) error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return fmt.Errorf("masterdns adapter is already running")
	}
	m.mu.Unlock()

	cfg, err := parseMasterDNSConfig(configContent)
	if err != nil {
		return err
	}
	bin, err := findBinary("masterdnsvpn-client")
	if err != nil {
		return fmt.Errorf("masterdnsvpn-client binary not found in bin folder: %w", err)
	}

	appData := ensureNexVPNTempDir()
	if appData == "" {
		appData = os.TempDir()
	}
	workDir := filepath.Join(appData, "masterdns_data")
	if err := os.MkdirAll(workDir, 0700); err != nil {
		return fmt.Errorf("failed to create masterdns data directory: %w", err)
	}
	resolversPath := filepath.Join(workDir, "client_resolvers.txt")
	if err := os.WriteFile(resolversPath, []byte(strings.Join(cfg.Resolvers, "\n")+"\n"), 0600); err != nil {
		return fmt.Errorf("failed to write resolver list: %w", err)
	}
	cfgPath := filepath.Join(workDir, "client_config.json")
	cfgBytes, err := json.MarshalIndent(masterDNSClientConfig(cfg, resolversPath), "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal masterdns config: %w", err)
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0600); err != nil {
		return fmt.Errorf("failed to write masterdns config: %w", err)
	}

	bridge, err := startLocalHTTPProxy(fmt.Sprintf("127.0.0.1:%d", masterDNSHTTPPort), fmt.Sprintf("127.0.0.1:%d", masterDNSSocksPort))
	if err != nil {
		return fmt.Errorf("failed to start local HTTP proxy bridge on %d: %w", masterDNSHTTPPort, err)
	}

	cmd := exec.CommandContext(ctx, bin, masterDNSClientArgs(cfgPath, resolversPath)...)
	cmd.Dir = workDir
	cmd.SysProcAttr = sysproc.HideWindowAttr()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = bridge.Close()
		return fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = bridge.Close()
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = bridge.Close()
		return fmt.Errorf("failed to start masterdnsvpn-client: %w", err)
	}
	sysproc.AssignCmdToJobObject(cmd)

	m.mu.Lock()
	m.cmd = cmd
	m.running = true
	m.bridge = bridge
	m.configPath = cfgPath
	m.resolversPath = resolversPath
	m.mu.Unlock()

	m.log("info", fmt.Sprintf("MasterDnsVPN tunnel started (domain: %s, resolvers: %d, SOCKS: %d, HTTP: %d)", cfg.Domain, len(cfg.Resolvers), masterDNSSocksPort, masterDNSHTTPPort))

	go m.streamLogs(stdout, "stdout")
	go m.streamLogs(stderr, "stderr")

	go func() {
		waitErr := cmd.Wait()
		m.mu.Lock()
		m.running = false
		m.cmd = nil
		if m.bridge != nil {
			_ = m.bridge.Close()
			m.bridge = nil
		}
		_ = os.Remove(m.configPath)
		m.configPath = ""
		onExit := m.onExit
		m.mu.Unlock()

		if onExit != nil {
			if waitErr != nil {
				m.log("error", fmt.Sprintf("MasterDnsVPN exited: %v", waitErr))
				onExit(waitErr)
			} else {
				m.log("warning", "MasterDnsVPN engine terminated")
				onExit(fmt.Errorf("masterdnsvpn-client stopped unexpectedly"))
			}
		}
	}()

	return nil
}

func (m *MasterDNSAdapter) streamLogs(r io.Reader, pipeName string) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		m.log("debug", fmt.Sprintf("[%s] %s", pipeName, line))
	}
}

// Stop terminates the MasterDnsVPN client and closes the local bridge.
func (m *MasterDNSAdapter) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	bridge := m.bridge
	cfgPath := m.configPath
	resolversPath := m.resolversPath
	m.running = false
	m.cmd = nil
	m.bridge = nil
	m.configPath = ""
	m.resolversPath = ""
	m.onExit = nil
	m.mu.Unlock()

	if bridge != nil {
		_ = bridge.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = KillProcessTree(cmd.Process.Pid)
	}
	if cfgPath != "" {
		_ = os.Remove(cfgPath)
	}
	if resolversPath != "" {
		_ = os.Remove(resolversPath)
	}
	return nil
}
