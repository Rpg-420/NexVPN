package protocols

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/conn"
	"github.com/amnezia-vpn/amneziawg-go/device"
	"github.com/amnezia-vpn/amneziawg-go/tun"

	"nexvpn/internal/config"
)

// amneziaObfuscationKeys is the ordered subset of AmneziaWG [Interface] keys
// passed to the device UAPI. Order is only for deterministic output in tests.
var amneziaObfuscationKeys = []string{
	"jc", "jmin", "jmax", "s1", "s2",
	"h1", "h2", "h3", "h4",
	"i1", "i2", "i3", "i4", "i5",
	"j1", "j2", "j3", "itime",
}

// amneziaConfig is the subset of an AmneziaWG .conf the in-process device
// needs. Keys are converted to the hex form the UAPI expects.
type amneziaConfig struct {
	privateKey  string
	publicKey   string
	preshared   string
	endpoint    string
	addresses   []string
	allowedIPs  []string
	mtu         int
	keepalive   int
	obfuscation [][2]string
}

// wgKeyToHex converts a base64 WireGuard key (as written in .conf files) into
// the 64-char hex form the UAPI accepts.
func wgKeyToHex(value string) (string, error) {
	value = strings.TrimSpace(value)
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		if raw2, err2 := base64.RawStdEncoding.DecodeString(value); err2 == nil {
			raw, err = raw2, nil
		} else {
			return "", fmt.Errorf("invalid WireGuard key %q: %w", value, err)
		}
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("invalid WireGuard key: expected 32 bytes, got %d", len(raw))
	}
	return hex.EncodeToString(raw), nil
}

// parseAmneziaConfig reads an AmneziaWG .conf file (INI layout) into the
// structure the UAPI builder and interface setup consume.
func parseAmneziaConfig(conf string) (*amneziaConfig, error) {
	cfg := &amneziaConfig{mtu: 1280}
	section := ""
	obf := map[string]string{}
	seenPrivate := false

	scanner := bufio.NewScanner(strings.NewReader(conf))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch section {
		case "interface":
			switch key {
			case "privatekey":
				h, err := wgKeyToHex(val)
				if err != nil {
					return nil, err
				}
				cfg.privateKey = h
				seenPrivate = true
			case "address":
				for _, a := range strings.Split(val, ",") {
					a = strings.TrimSpace(a)
					if a == "" {
						continue
					}
					if !strings.Contains(a, "/") {
						if strings.Contains(a, ":") {
							a += "/128"
						} else {
							a += "/32"
						}
					}
					cfg.addresses = append(cfg.addresses, a)
				}
			case "mtu":
				if m, err := strconv.Atoi(val); err == nil && m > 0 {
					cfg.mtu = m
				}
			default:
				for _, ok := range amneziaObfuscationKeys {
					if key == ok && val != "" {
						obf[key] = val
					}
				}
			}
		case "peer":
			switch key {
			case "publickey":
				h, err := wgKeyToHex(val)
				if err != nil {
					return nil, err
				}
				cfg.publicKey = h
			case "presharedkey":
				h, err := wgKeyToHex(val)
				if err != nil {
					return nil, err
				}
				cfg.preshared = h
			case "endpoint":
				cfg.endpoint = val
			case "allowedips":
				for _, a := range strings.Split(val, ",") {
					a = strings.TrimSpace(a)
					if a != "" {
						cfg.allowedIPs = append(cfg.allowedIPs, a)
					}
				}
			case "persistentkeepalive":
				if k, err := strconv.Atoi(val); err == nil && k > 0 {
					cfg.keepalive = k
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !seenPrivate {
		return nil, fmt.Errorf("invalid AmneziaWG config: missing [Interface] PrivateKey")
	}
	if cfg.publicKey == "" || cfg.endpoint == "" {
		return nil, fmt.Errorf("invalid AmneziaWG config: missing [Peer] PublicKey or Endpoint")
	}
	if len(cfg.addresses) == 0 {
		cfg.addresses = []string{"172.16.0.2/32"}
	}
	if len(cfg.allowedIPs) == 0 {
		cfg.allowedIPs = []string{"0.0.0.0/0", "::/0"}
	}
	for _, k := range amneziaObfuscationKeys {
		if v, ok := obf[k]; ok {
			cfg.obfuscation = append(cfg.obfuscation, [2]string{k, v})
		}
	}
	return cfg, nil
}

// amneziaUAPI renders the set=1 UAPI payload for the device. fwmark is only
// used on Linux, where it is what keeps the encrypted UDP packets out of the
// tunnel route (the same trick wg-quick uses).
func amneziaUAPI(cfg *amneziaConfig, fwmark int) string {
	var b strings.Builder
	b.WriteString("set=1\n")
	b.WriteString("private_key=" + cfg.privateKey + "\n")
	if fwmark > 0 {
		fmt.Fprintf(&b, "fwmark=%d\n", fwmark)
	}
	for _, kv := range cfg.obfuscation {
		b.WriteString(kv[0] + "=" + kv[1] + "\n")
	}
	b.WriteString("\n")
	b.WriteString("public_key=" + cfg.publicKey + "\n")
	if cfg.preshared != "" {
		b.WriteString("preshared_key=" + cfg.preshared + "\n")
	}
	b.WriteString("endpoint=" + cfg.endpoint + "\n")
	if cfg.keepalive > 0 {
		fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", cfg.keepalive)
	}
	for _, a := range cfg.allowedIPs {
		b.WriteString("allowed_ip=" + a + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

// AmneziaWGAdapter runs AmneziaWG in-process via the amneziawg-go library.
//
// It is only chosen for profiles that actually carry AmneziaWG obfuscation
// parameters (see dispatcher.Decide). Plain WireGuard keeps using sing-box.
type AmneziaWGAdapter struct {
	mu       sync.RWMutex
	dev      *device.Device
	tdev     tun.Device
	iface    string
	endpoint string
	running  bool
	started  time.Time
	logger   LoggerFunc
	onExit   OnExitFunc

	bytesRx int64
	bytesTx int64
}

// NewAmneziaWGAdapter creates an adapter around the amneziawg-go device.
func NewAmneziaWGAdapter() *AmneziaWGAdapter {
	return &AmneziaWGAdapter{}
}

func (a *AmneziaWGAdapter) Name() config.Protocol {
	return config.ProtocolAmneziaWG
}

func (a *AmneziaWGAdapter) SetLogger(fn LoggerFunc) {
	a.mu.Lock()
	a.logger = fn
	a.mu.Unlock()
}

func (a *AmneziaWGAdapter) SetOnExit(fn OnExitFunc) {
	a.mu.Lock()
	a.onExit = fn
	a.mu.Unlock()
}

func (a *AmneziaWGAdapter) log(level, msg string) {
	a.mu.RLock()
	logger := a.logger
	a.mu.RUnlock()
	if logger != nil {
		logger(level, msg, "amneziawg")
	}
}

func (a *AmneziaWGAdapter) IsRunning() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.running
}

func (a *AmneziaWGAdapter) Start(ctx context.Context, configContent string) error {
	cfg, err := parseAmneziaConfig(configContent)
	if err != nil {
		return err
	}

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return fmt.Errorf("AmneziaWG is already running")
	}
	a.mu.Unlock()

	if err := ensureAmneziaWintunPath(); err != nil {
		return err
	}

	ifaceName := "NexVPN-AWG"
	if runtime.GOOS == "darwin" {
		ifaceName = "utun"
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return fmt.Errorf("AmneziaWG is only supported on Windows and Linux in this build")
	}

	tdev, err := tun.CreateTUN(ifaceName, cfg.mtu)
	if err != nil {
		return fmt.Errorf("failed to create AmneziaWG tunnel interface: %w", err)
	}
	actualName, _ := tdev.Name()

	dev := device.NewDevice(tdev, conn.NewDefaultBind(), &device.Logger{
		Verbosef: func(format string, args ...any) {
			a.log("debug", fmt.Sprintf(format, args...))
		},
		Errorf: func(format string, args ...any) {
			// Device-level errors are not fatal on their own; they are logged
			// so a handshake/DNS problem is visible in the app log.
			a.log("error", fmt.Sprintf(format, args...))
		},
	})

	fwmark := 0
	if runtime.GOOS == "linux" {
		fwmark = 51820
	}
	if err := dev.IpcSet(amneziaUAPI(cfg, fwmark)); err != nil {
		dev.Close()
		return fmt.Errorf("failed to configure AmneziaWG device: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return fmt.Errorf("failed to bring up AmneziaWG device: %w", err)
	}

	endpointHost := cfg.endpoint
	if idx := strings.LastIndex(endpointHost, ":"); idx > 0 {
		endpointHost = strings.Trim(endpointHost[:idx], "[]")
	}

	if err := amneziaSetupInterface(actualName, cfg.addresses, cfg.mtu, endpointHost); err != nil {
		dev.Close()
		return fmt.Errorf("failed to configure AmneziaWG interface %s: %w", actualName, err)
	}

	a.mu.Lock()
	a.dev = dev
	a.tdev = tdev
	a.iface = actualName
	a.endpoint = endpointHost
	a.running = true
	a.started = time.Now()
	a.bytesRx = 0
	a.bytesTx = 0
	a.mu.Unlock()

	a.log("info", fmt.Sprintf("AmneziaWG interface %s is up (endpoint %s)", actualName, cfg.endpoint))

	// Context cancellation is the adapter's stop signal, mirroring how the
	// process-based adapters behave.
	go func() {
		<-ctx.Done()
		_ = a.Stop()
	}()

	return nil
}

func (a *AmneziaWGAdapter) Stop() error {
	a.mu.Lock()
	dev := a.dev
	iface := a.iface
	endpoint := a.endpoint
	if !a.running && dev == nil {
		a.mu.Unlock()
		return nil
	}
	a.running = false
	a.dev = nil
	a.tdev = nil
	a.mu.Unlock()

	if iface != "" {
		amneziaTeardownInterface(iface, endpoint)
	}
	if dev != nil {
		dev.Close()
	}
	a.log("info", "AmneziaWG stopped")
	return nil
}

// GetStats reads the peer counters from the device UAPI.
func (a *AmneziaWGAdapter) GetStats() (int64, int64, error) {
	a.mu.RLock()
	dev := a.dev
	a.mu.RUnlock()
	if dev == nil {
		return 0, 0, nil
	}
	raw, err := dev.IpcGet()
	if err != nil {
		return 0, 0, err
	}
	var rx, tx int64
	for _, line := range strings.Split(raw, "\n") {
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "rx_bytes":
			if v, err := strconv.ParseInt(kv[1], 10, 64); err == nil {
				rx += v
			}
		case "tx_bytes":
			if v, err := strconv.ParseInt(kv[1], 10, 64); err == nil {
				tx += v
			}
		}
	}
	a.mu.Lock()
	a.bytesRx = rx
	a.bytesTx = tx
	a.mu.Unlock()
	return rx, tx, nil
}
