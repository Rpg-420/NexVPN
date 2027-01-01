package protocols

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseMasterDNSConfig(t *testing.T) {
	cfg, err := parseMasterDNSConfig(`{"domain":"V.Example.com","encryption_method":2,"encryption_key":"secret","resolvers":["8.8.8.8","1.1.1.1:5353"]}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Domain != "v.example.com" {
		t.Fatalf("domain = %q", cfg.Domain)
	}
	if len(cfg.Resolvers) != 2 || cfg.Resolvers[0] != "8.8.8.8:53" || cfg.Resolvers[1] != "1.1.1.1:5353" {
		t.Fatalf("resolvers = %v", cfg.Resolvers)
	}

	for _, bad := range []string{
		"",
		"{}",
		`{"domain":"v.example.com","encryption_method":1}`,
		`{"domain":"v.example.com","encryption_method":9,"encryption_key":"k"}`,
		"not json",
	} {
		if _, err := parseMasterDNSConfig(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}

	none, err := parseMasterDNSConfig(`{"domain":"v.example.com","encryption_method":0}`)
	if err != nil {
		t.Fatalf("method 0 must not require a key: %v", err)
	}
	if len(none.Resolvers) != 2 {
		t.Fatalf("default resolver list should have two entries, got %v", none.Resolvers)
	}
}

func TestMasterDNSClientConfig(t *testing.T) {
	cfg, err := parseMasterDNSConfig(`{"domain":"v.example.com","encryption_method":3,"encryption_key":"k","resolvers":["8.8.8.8"]}`)
	if err != nil {
		t.Fatal(err)
	}
	obj := masterDNSClientConfig(cfg, "/tmp/resolvers.txt")
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.ToLower(string(b))
	for _, want := range []string{
		`"protocol_type":"socks5"`,
		`"listen_ip":"127.0.0.1"`,
		`"listen_port":10808`,
		`"domains":["v.example.com"]`,
		`"data_encryption_method":3`,
		`"encryption_key":"k"`,
		`"resolvers_file_path":"/tmp/resolvers.txt"`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("client config missing %s: %s", want, raw)
		}
	}
	args := masterDNSClientArgs("cfg.json", "res.txt")
	if strings.Join(args, " ") != "-json cfg.json -resolvers res.txt" {
		t.Fatalf("unexpected args: %v", args)
	}
}
