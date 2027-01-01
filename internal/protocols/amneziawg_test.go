package protocols

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func amneziaTestConf() string {
	priv := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))
	pub := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 32))
	return "[Interface]\n" +
		"PrivateKey = " + priv + "\n" +
		"Address = 172.16.0.2/32, fd00::2/128\n" +
		"DNS = 1.1.1.1\n" +
		"MTU = 1320\n" +
		"Jc = 4\n" +
		"Jmin = 40\n" +
		"Jmax = 70\n" +
		"S1 = 10\n" +
		"S2 = 20\n" +
		"H1 = 1234567\n" +
		"H2 = 2345678\n" +
		"H3 = 3456789\n" +
		"H4 = 4567890\n" +
		"\n[Peer]\n" +
		"PublicKey = " + pub + "\n" +
		"PresharedKey = " + priv + "\n" +
		"Endpoint = 162.159.192.1:2408\n" +
		"AllowedIPs = 0.0.0.0/0, ::/0\n" +
		"PersistentKeepalive = 25\n"
}

func TestParseAmneziaConfigAndUAPI(t *testing.T) {
	cfg, err := parseAmneziaConfig(amneziaTestConf())
	if err != nil {
		t.Fatalf("parseAmneziaConfig: %v", err)
	}
	if cfg.mtu != 1320 {
		t.Fatalf("mtu = %d, want 1320", cfg.mtu)
	}
	if len(cfg.privateKey) != 64 || strings.ContainsAny(cfg.privateKey, "=+/") {
		t.Fatalf("private key was not converted to hex: %q", cfg.privateKey)
	}
	if len(cfg.addresses) != 2 || cfg.addresses[0] != "172.16.0.2/32" {
		t.Fatalf("addresses = %v", cfg.addresses)
	}
	if cfg.endpoint != "162.159.192.1:2408" || cfg.keepalive != 25 {
		t.Fatalf("endpoint/keepalive = %q / %d", cfg.endpoint, cfg.keepalive)
	}

	uapi := amneziaUAPI(cfg, 0)
	for _, want := range []string{
		"set=1\n", "private_key=" + cfg.privateKey, "jc=4", "jmin=40", "jmax=70",
		"s1=10", "s2=20", "h1=1234567", "h4=4567890",
		"public_key=" + cfg.publicKey, "preshared_key=" + cfg.preshared,
		"endpoint=162.159.192.1:2408", "persistent_keepalive_interval=25",
		"allowed_ip=0.0.0.0/0", "allowed_ip=::/0",
	} {
		if !strings.Contains(uapi, want) {
			t.Errorf("UAPI missing %q:\n%s", want, uapi)
		}
	}
	if strings.Contains(amneziaUAPI(cfg, 0), "fwmark=") {
		t.Error("fwmark must only be set on Linux")
	}
	if !strings.Contains(amneziaUAPI(cfg, 51820), "fwmark=51820") {
		t.Error("Linux fwmark was not emitted")
	}
}

func TestParseAmneziaConfigRejectsMissingKeys(t *testing.T) {
	if _, err := parseAmneziaConfig("[Interface]\nAddress = 10.0.0.2/32\n"); err == nil {
		t.Fatal("config without PrivateKey/Peer must be rejected")
	}
	if _, err := parseAmneziaConfig("[Interface]\nPrivateKey = not-base64\n"); err == nil {
		t.Fatal("malformed key must be rejected")
	}
}
