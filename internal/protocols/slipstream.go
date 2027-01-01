package protocols

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"nexvpn/internal/config"
	"nexvpn/internal/sysproc"
)

// SlipstreamConfig is the JSON profile content stored for a Slipstream DNS
// tunnel. Slipstream carries QUIC packets inside DNS queries and answers, so
// it still works when every TCP/UDP port except the resolver's DNS port is
// blocked.
type SlipstreamConfig struct {
	Domain              string   `json:"domain"`
	Resolver            string   `json:"resolver,omitempty"`
	Resolvers           []string `json:"resolvers,omitempty"`
	Authoritative       string   `json:"authoritative,omitempty"`
	CongestionControl   string   `json:"congestion_control,omitempty"`
	KeepAliveIntervalMs int      `json:"keep_alive_interval_ms,omitempty"`
}

const (
	slipstreamSocksPort = 10808
	slipstreamHTTPPort  = 10809
)

// SlipstreamAdapter runs the slipstream-client binary and bridges its local
// SOCKS5 listener onto the HTTP proxy port the rest of the app expects.
type SlipstreamAdapter struct {
	mu      sync.RWMutex
	cmd     *exec.Cmd
	running bool
	logger  LoggerFunc
	onExit  OnExitFunc
	bridge  net.Listener
}

func NewSlipstreamAdapter() *SlipstreamAdapter {
	return &SlipstreamAdapter{}
}

func (s *SlipstreamAdapter) Name() config.Protocol {
	return config.ProtocolSlipstream
}

func (s *SlipstreamAdapter) SetLogger(fn LoggerFunc) {
	s.mu.Lock()
	s.logger = fn
	s.mu.Unlock()
}

func (s *SlipstreamAdapter) SetOnExit(fn OnExitFunc) {
	s.mu.Lock()
	s.onExit = fn
	s.mu.Unlock()
}

func (s *SlipstreamAdapter) log(level, msg string) {
	s.mu.RLock()
	logger := s.logger
	s.mu.RUnlock()
	if logger != nil {
		logger(level, msg, "slipstream")
	}
}

func (s *SlipstreamAdapter) IsRunning() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

func (s *SlipstreamAdapter) GetStats() (int64, int64, error) {
	return 0, 0, nil
}

// parseSlipstreamConfig decodes and validates profile JSON.
func parseSlipstreamConfig(configContent string) (SlipstreamConfig, error) {
	var cfg SlipstreamConfig
	if strings.TrimSpace(configContent) == "" {
		return cfg, fmt.Errorf("slipstream profile is missing its domain and resolver")
	}
	if err := json.Unmarshal([]byte(configContent), &cfg); err != nil {
		return cfg, fmt.Errorf("invalid slipstream profile: %w", err)
	}
	cfg.Domain = strings.ToLower(strings.TrimSpace(cfg.Domain))
	if cfg.Domain == "" {
		return cfg, fmt.Errorf("slipstream profile has no tunnel domain")
	}
	cfg.Resolver = strings.TrimSpace(cfg.Resolver)
	if cfg.Resolver == "" && len(cfg.Resolvers) == 0 {
		return cfg, fmt.Errorf("slipstream profile has no DNS resolver")
	}
	if cfg.CongestionControl == "" {
		cfg.CongestionControl = "dcubic"
	}
	if cfg.KeepAliveIntervalMs <= 0 {
		cfg.KeepAliveIntervalMs = 400
	}
	return cfg, nil
}

// slipstreamClientArgs is the exact CLI surface handed to slipstream-client.
// The local SOCKS port is fixed at 10808 because the engine probes, verifies
// and routes through that port for every proxy core.
func slipstreamClientArgs(cfg SlipstreamConfig) []string {
	args := []string{
		"--tcp-listen-host", "127.0.0.1",
		"--tcp-listen-port", strconv.Itoa(slipstreamSocksPort),
		"--domain", cfg.Domain,
		"--congestion-control", cfg.CongestionControl,
		"--keep-alive-interval", strconv.Itoa(cfg.KeepAliveIntervalMs),
	}
	if cfg.Resolver != "" {
		args = append(args, "--resolver", cfg.Resolver)
	}
	for _, r := range cfg.Resolvers {
		if r = strings.TrimSpace(r); r != "" && r != cfg.Resolver {
			args = append(args, "--resolver", r)
		}
	}
	if a := strings.TrimSpace(cfg.Authoritative); a != "" {
		args = append(args, "--authoritative", a)
	}
	return args
}

// Start launches slipstream-client and the local HTTP->SOCKS bridge.
func (s *SlipstreamAdapter) Start(ctx context.Context, configContent string) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("slipstream adapter is already running")
	}
	s.mu.Unlock()

	cfg, err := parseSlipstreamConfig(configContent)
	if err != nil {
		return err
	}

	bin, err := findBinary("slipstream-client")
	if err != nil {
		return fmt.Errorf("slipstream-client binary not found in bin folder: %w", err)
	}

	bridge, err := startLocalHTTPProxy(fmt.Sprintf("127.0.0.1:%d", slipstreamHTTPPort), fmt.Sprintf("127.0.0.1:%d", slipstreamSocksPort))
	if err != nil {
		return fmt.Errorf("failed to start local HTTP proxy bridge on %d: %w", slipstreamHTTPPort, err)
	}

	cmd := exec.CommandContext(ctx, bin, slipstreamClientArgs(cfg)...)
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
		return fmt.Errorf("failed to start slipstream-client: %w", err)
	}
	sysproc.AssignCmdToJobObject(cmd)

	s.mu.Lock()
	s.cmd = cmd
	s.running = true
	s.bridge = bridge
	s.mu.Unlock()

	s.log("info", fmt.Sprintf("Slipstream DNS tunnel started (domain: %s, resolver: %s, SOCKS: %d, HTTP: %d)", cfg.Domain, cfg.Resolver, slipstreamSocksPort, slipstreamHTTPPort))

	go s.streamLogs(stdout, "stdout")
	go s.streamLogs(stderr, "stderr")

	go func() {
		waitErr := cmd.Wait()
		s.mu.Lock()
		s.running = false
		s.cmd = nil
		if s.bridge != nil {
			_ = s.bridge.Close()
			s.bridge = nil
		}
		onExit := s.onExit
		s.mu.Unlock()

		if onExit != nil {
			if waitErr != nil {
				s.log("error", fmt.Sprintf("Slipstream exited: %v", waitErr))
				onExit(waitErr)
			} else {
				s.log("warning", "Slipstream engine terminated")
				onExit(fmt.Errorf("slipstream-client stopped unexpectedly"))
			}
		}
	}()

	return nil
}

func (s *SlipstreamAdapter) streamLogs(r io.Reader, pipeName string) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		s.log("debug", fmt.Sprintf("[%s] %s", pipeName, line))
	}
}

// Stop terminates the slipstream core and closes the local bridge.
func (s *SlipstreamAdapter) Stop() error {
	s.mu.Lock()
	cmd := s.cmd
	bridge := s.bridge
	s.running = false
	s.cmd = nil
	s.bridge = nil
	s.onExit = nil
	s.mu.Unlock()

	if bridge != nil {
		_ = bridge.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = KillProcessTree(cmd.Process.Pid)
	}
	return nil
}

// startLocalHTTPProxy listens on listenAddr and forwards HTTP proxy requests
// through the SOCKS5 server at socksAddr. slipstream-client's local listener
// speaks SOCKS5 only (the server side forwards to a SOCKS5 service), while
// Windows' system proxy is HTTP-only, so one bridge covers both.
func startLocalHTTPProxy(listenAddr, socksAddr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go handleHTTPProxyConn(client, socksAddr)
		}
	}()
	return ln, nil
}

func handleHTTPProxyConn(client net.Conn, socksAddr string) {
	defer func() { _ = client.Close() }()

	br := bufio.NewReader(client)
	requestLine, err := br.ReadString('\n')
	if err != nil {
		return
	}
	fields := strings.Fields(requestLine)
	if len(fields) < 3 {
		return
	}
	method, target, proto := fields[0], fields[1], fields[2]

	var headers strings.Builder
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		headers.WriteString(line)
	}

	if strings.EqualFold(method, "CONNECT") {
		host, port, err := splitHostPortDefault(target, 443)
		if err != nil {
			_, _ = client.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			return
		}
		remote, err := dialSOCKS5(socksAddr, host, port)
		if err != nil {
			_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
			return
		}
		defer func() { _ = remote.Close() }()
		if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
			return
		}
		relay(client, br, remote)
		return
	}

	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		_, _ = client.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		return
	}
	host, port, err := splitHostPortDefault(u.Host, 80)
	if err != nil {
		_, _ = client.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		return
	}
	remote, err := dialSOCKS5(socksAddr, host, port)
	if err != nil {
		_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer func() { _ = remote.Close() }()

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	if _, err := fmt.Fprintf(remote, "%s %s %s\r\n", method, path, proto); err != nil {
		return
	}
	if _, err := remote.Write([]byte(headers.String())); err != nil {
		return
	}
	if _, err := remote.Write([]byte("\r\n")); err != nil {
		return
	}
	relay(client, br, remote)
}

func relay(client net.Conn, br *bufio.Reader, remote net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(remote, br)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, remote)
		done <- struct{}{}
	}()
	<-done
}

func splitHostPortDefault(hostPort string, defaultPort int) (string, int, error) {
	if h, p, err := net.SplitHostPort(hostPort); err == nil {
		port, err := strconv.Atoi(p)
		if err != nil {
			return "", 0, err
		}
		return h, port, nil
	}
	if hostPort == "" {
		return "", 0, fmt.Errorf("empty host")
	}
	return hostPort, defaultPort, nil
}

// dialSOCKS5 opens a CONNECT tunnel through a no-auth SOCKS5 proxy.
func dialSOCKS5(proxyAddr, host string, port int) (net.Conn, error) {
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	resp := make([]byte, 2)
	if _, err := io.ReadFull(conn, resp); err != nil || resp[0] != 0x05 || resp[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("SOCKS5 handshake failed")
	}

	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 0x01)
			req = append(req, v4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			_ = conn.Close()
			return nil, fmt.Errorf("hostname too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	var p [2]byte
	binary.BigEndian.PutUint16(p[:], uint16(port))
	req = append(req, p[:]...)
	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, err
	}
	reply := make([]byte, 4)
	if _, err := io.ReadFull(conn, reply); err != nil || reply[0] != 0x05 || reply[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("SOCKS5 connect failed")
	}
	switch reply[3] {
	case 0x01:
		_, _ = io.ReadFull(conn, make([]byte, 4+2))
	case 0x03:
		lenBuf := make([]byte, 1)
		if _, err := io.ReadFull(conn, lenBuf); err != nil {
			_ = conn.Close()
			return nil, err
		}
		_, _ = io.ReadFull(conn, make([]byte, int(lenBuf[0])+2))
	case 0x04:
		_, _ = io.ReadFull(conn, make([]byte, 16+2))
	default:
		_ = conn.Close()
		return nil, fmt.Errorf("unsupported SOCKS5 address type")
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}
