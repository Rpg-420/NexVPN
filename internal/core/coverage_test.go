package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"nexvpn/internal/config"
	"nexvpn/internal/protocols"
)

func TestExtractZipExtractsOnlyExpectedFiles(t *testing.T) {
	target := exeName("xray")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"Xray-26/xray" + strings.TrimPrefix(target, "xray"): "binary",
		"Xray-26/readme.txt": "ignored",
		"../../escape/xray" + strings.TrimPrefix(target, "xray"): "traversal",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}

	root := t.TempDir()
	dest := filepath.Join(root, "bin")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(buf.Bytes(), dest, "xray"); err != nil {
		t.Fatalf("extractZip: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dest, target))
	if err != nil {
		t.Fatalf("expected %s to be extracted: %v", target, err)
	}
	if len(data) == 0 {
		t.Fatal("extracted binary is empty")
	}
	if _, err := os.Stat(filepath.Join(dest, "readme.txt")); !os.IsNotExist(err) {
		t.Fatalf("unrelated archive entry must not be extracted, got err=%v", err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 || entries[0].Name() != "bin" {
		t.Fatalf("archive escaped target directory: %v", entries)
	}
}

func TestExtractZipRejectsArchiveWithoutTarget(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("readme.txt")
	_, _ = w.Write([]byte("hello"))
	_ = zw.Close()

	if err := extractZip(buf.Bytes(), t.TempDir(), "xray"); err == nil {
		t.Fatal("expected an error when the target binary is missing")
	}
}

func TestExtractTarGzExtractsTarget(t *testing.T) {
	target := exeName("xray")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("binary")
	if err := tw.WriteHeader(&tar.Header{Name: "xray-26/xray" + strings.TrimPrefix(target, "xray"), Mode: 0755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	if err := extractTarGz(buf.Bytes(), dest, "xray"); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, target)); err != nil {
		t.Fatalf("expected target in %s: %v", dest, err)
	}
}

func TestExtractTarGzMissingTarget(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("nope")
	_ = tw.WriteHeader(&tar.Header{Name: "readme.txt", Mode: 0644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()

	if err := extractTarGz(buf.Bytes(), t.TempDir(), "xray"); err == nil {
		t.Fatal("expected missing-target error")
	}
}

func TestSanitizeRawSingBoxJSON(t *testing.T) {
	raw := `{
		"dns": {"servers": [{"type": "local", "detour": "proxy", "tag": "dns"}]},
		"endpoints": [{"type": "wireguard", "detour": "proxy", "address": ["fe80::1", "172.16.0.2/32"], "peers": [{"address": "1.2.3.4"}]}],
		"outbounds": [{"type": "vless", "transport": {"type": "httpupgrade", "host": "example.com", "headers": {"Host": "example.com"}}}]
	}`
	out := sanitizeRawSingBoxJSON(raw)
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatalf("sanitized config is not valid JSON: %v", err)
	}

	dns := cfg["dns"].(map[string]interface{})
	server := dns["servers"].([]interface{})[0].(map[string]interface{})
	if server["type"] != "udp" || server["server"] != "8.8.8.8" {
		t.Fatalf("local DNS server not rewritten: %v", server)
	}
	if _, ok := server["detour"]; ok {
		t.Fatal("detour must be removed from local DNS server")
	}

	ep := cfg["endpoints"].([]interface{})[0].(map[string]interface{})
	if _, ok := ep["detour"]; ok {
		t.Fatal("detour must be removed from wireguard endpoint")
	}
	addrs := ep["address"].([]interface{})
	if len(addrs) != 1 || addrs[0] != "172.16.0.2/32" {
		t.Fatalf("expected only IPv4 addresses to remain, got %v", addrs)
	}
	peer := ep["peers"].([]interface{})[0].(map[string]interface{})
	if got := peer["allowed_ips"].([]interface{}); len(got) != 1 || got[0] != "0.0.0.0/0" {
		t.Fatalf("peer allowed_ips not normalised: %v", got)
	}

	transport := cfg["outbounds"].([]interface{})[0].(map[string]interface{})["transport"].(map[string]interface{})
	if _, ok := transport["headers"]; ok {
		t.Fatal("httpupgrade headers must be dropped when host is present")
	}

	if got := sanitizeRawSingBoxJSON("not json"); got != "not json" {
		t.Fatalf("invalid JSON must be returned unchanged, got %q", got)
	}
}

func TestDecideNilProfile(t *testing.T) {
	if _, err := NewSmartCoreDispatcher().Decide(nil, config.Settings{}); err == nil {
		t.Fatal("Decide(nil) must return an error")
	}
}

func TestDecideSelectsCoreByProfile(t *testing.T) {
	d := NewSmartCoreDispatcher()
	vless := "vless://9cf8b982-263a-44d5-a8c6-111111111111@198.51.100.1:443?security=tls&sni=example.com&type=tcp#Node"
	wgConf := "[Interface]\nPrivateKey = aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=\nAddress = 172.16.0.2/32\nDNS = 1.1.1.1\nMTU = 1280\n[Peer]\nPublicKey = bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb=\nAllowedIPs = 0.0.0.0/0\nEndpoint = 162.159.192.1:2408\n"
	amneziaConf := "[Interface]\nPrivateKey = aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=\nAddress = 10.0.0.2/32\nJc = 4\nJmin = 40\nJmax = 70\nS1 = 10\nS2 = 20\nH1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n[Peer]\nPublicKey = bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb=\nAllowedIPs = 0.0.0.0/0\nEndpoint = 198.51.100.1:51820\n"

	cases := []struct {
		name     string
		profile  config.Profile
		settings config.Settings
		want     config.Protocol
		wantErr  bool
	}{
		{
			name:     "vless system proxy uses xray",
			profile:  config.Profile{Name: "vless", RawURI: vless, Server: "198.51.100.1"},
			settings: config.Settings{ProxyMode: "system_proxy", RoutingMode: "bypass_iran", V2RayCore: "auto"},
			want:     config.ProtocolXray,
		},
		{
			name:     "vless tun uses sing-box",
			profile:  config.Profile{Name: "vless", RawURI: vless, Server: "198.51.100.1"},
			settings: config.Settings{ProxyMode: "tun", RoutingMode: "bypass_iran"},
			want:     config.ProtocolSingBox,
		},
		{
			name:     "wireguard conf uses sing-box",
			profile:  config.Profile{Name: "wg", Protocol: config.ProtocolWireGuard, ConfigContent: wgConf},
			settings: config.Settings{ProxyMode: "system_proxy", RoutingMode: "bypass_iran"},
			want:     config.ProtocolSingBox,
		},
		{
			name:     "slipstream profile uses dns tunnel adapter",
			profile:  config.Profile{Name: "dns", Protocol: config.ProtocolSlipstream, ConfigContent: `{"domain":"t.example.com","resolver":"1.1.1.1:53"}`},
			settings: config.Settings{ProxyMode: "system_proxy", RoutingMode: "bypass_iran"},
			want:     config.ProtocolSlipstream,
		},
		{
			name:     "amneziawg conf uses amneziawg adapter",
			profile:  config.Profile{Name: "awg", Protocol: config.ProtocolAmneziaWG, ConfigContent: amneziaConf},
			settings: config.Settings{ProxyMode: "tun", RoutingMode: "bypass_iran"},
			want:     config.ProtocolAmneziaWG,
		},
		{
			name:     "custom xray json stays xray",
			profile:  config.Profile{Name: "custom-xray", ConfigContent: `{"inbounds":[],"outbounds":[],"routing":{}}`},
			settings: config.Settings{},
			want:     config.ProtocolXray,
		},
		{
			name:     "custom sing-box json stays sing-box",
			profile:  config.Profile{Name: "custom-sb", ConfigContent: `{"outbounds":[]}`},
			settings: config.Settings{},
			want:     config.ProtocolSingBox,
		},
		{
			name:    "profile with nothing usable errors",
			profile: config.Profile{Name: "empty"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision, err := d.Decide(&tc.profile, tc.settings)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if decision.CoreProtocol != tc.want {
				t.Fatalf("core protocol = %v, want %v", decision.CoreProtocol, tc.want)
			}
			if strings.TrimSpace(decision.ConfigContent) == "" {
				t.Fatal("decision carried no config content")
			}
			if decision.CoreName == "" || decision.Description == "" {
				t.Fatal("decision metadata must be populated")
			}
		})
	}
}

func TestDecisionHelpers(t *testing.T) {
	if !tunModeRequested(config.Settings{}) || !tunModeRequested(config.Settings{ProxyMode: "tun"}) {
		t.Fatal("empty and tun proxy modes must request TUN")
	}
	if tunModeRequested(config.Settings{ProxyMode: "system_proxy"}) {
		t.Fatal("system_proxy must not request TUN")
	}

	names := tunInterfaceCandidates()
	if len(names) != 9 || names[0] != "NexVPN-TUN" || names[8] != "NexVPN-TUN-9" {
		t.Fatalf("unexpected adapter candidates: %v", names)
	}

	scan := protocols.WintunGhostScan{}
	got := chooseTunInterfaceNameFromScan(scan)
	if runtime.GOOS == "windows" {
		if got != "NexVPN-TUN" {
			t.Fatalf("unknown scan must keep the default name, got %q", got)
		}
		ghosted := protocols.WintunGhostScan{Visible: map[string]bool{"Wi-Fi": true}, Bound: map[string]bool{"nexvpn-tun": true}}
		if chosen := chooseTunInterfaceNameFromScan(ghosted); chosen != "NexVPN-TUN-2" {
			t.Fatalf("ghosted default must move to the next candidate, got %q", chosen)
		}
	} else if got != "NexVPN-TUN" {
		t.Fatalf("non-Windows must always use default name, got %q", got)
	}
}

func TestEngineErrorClassification(t *testing.T) {
	if isConfigDecodeError(nil) || isTunAdapterError(nil) {
		t.Fatal("nil error must not classify as a core failure")
	}
	for _, msg := range []string{"decode config: bad", "cannot unmarshal object", "unknown field foo"} {
		if !isConfigDecodeError(errors.New(msg)) {
			t.Errorf("expected config decode error for %q", msg)
		}
	}
	if isConfigDecodeError(errors.New("connection refused")) {
		t.Fatal("network errors must not be treated as config decode errors")
	}
	for _, msg := range []string{"configure tun interface: failed", "start inbound/tun: boom", "Access is denied."} {
		if !isTunAdapterError(errors.New(msg)) {
			t.Errorf("expected TUN adapter error for %q", msg)
		}
	}
	if isTunAdapterError(errors.New("i/o timeout")) {
		t.Fatal("timeouts must not be treated as TUN adapter errors")
	}

	for _, name := range []string{"xray.exe", "XRAY", "sing-box.exe", "nexvpn", "openvpn.exe"} {
		if !isOwnCoreImage(name) {
			t.Errorf("expected %q to be an own core image", name)
		}
	}
	for _, name := range []string{"", "chrome.exe", "svchost.exe"} {
		if isOwnCoreImage(name) {
			t.Errorf("expected %q not to be an own core image", name)
		}
	}

	if durOrZero(time.Time{}) != 0 {
		t.Fatal("zero timestamp must report zero duration")
	}
	if got := durOrZero(time.Now().Add(-3 * time.Second)); got < 2 {
		t.Fatalf("expected about 3 seconds, got %d", got)
	}
}

func TestIsNonRoutableIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", true},
		{"10.1.2.3", true},
		{"192.168.1.1", true},
		{"172.16.0.1", true},
		{"169.254.1.1", true},
		{"0.0.0.0", true},
		{"255.255.255.255", true},
		{"::1", true},
		{"fe80::1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"2606:4700:4700::1111", false},
	}
	for _, c := range cases {
		if got := isNonRoutableIP(net.ParseIP(c.ip)); got != c.want {
			t.Errorf("isNonRoutableIP(%s) = %v, want %v", c.ip, got, c.want)
		}
	}
}

func TestWaitForPortFree(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if waitForPortFree(port, 150*time.Millisecond) {
		_ = ln.Close()
		t.Fatal("a port with an active listener must not report free")
	}
	_ = ln.Close()
	if !waitForPortFree(port, 2*time.Second) {
		t.Fatalf("released port %d must become free", port)
	}
}

func TestExtractZipSlipstreamClientNaming(t *testing.T) {
	target := exeName("slipstream-client")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{target, exeName("slipstream-server")} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("binary"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := extractZip(buf.Bytes(), dest, "slipstream"); err != nil {
		t.Fatalf("extractZip: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, target)); err != nil {
		t.Fatalf("expected %s: %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(dest, exeName("slipstream-server"))); !os.IsNotExist(err) {
		t.Fatal("server binary must not be extracted")
	}
}

func TestExtractZipMasterDnsVersionedClient(t *testing.T) {
	versioned := "MasterDnsVPN_Client_Windows_AMD64_v2026.11.18.210322-7198b45" + strings.TrimPrefix(exeName("masterdnsvpn-client"), "masterdnsvpn-client")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(versioned)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("binary"))
	_ = zw.Close()

	dest := t.TempDir()
	if err := extractZip(buf.Bytes(), dest, "masterdns"); err != nil {
		t.Fatalf("extractZip: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, exeName("masterdnsvpn-client"))); err != nil {
		t.Fatalf("versioned client must be installed under the fixed adapter name: %v", err)
	}
}
