package protocols

import (
	"bufio"
	"io"
	"net"
	"strings"
	"testing"
)

func TestParseSlipstreamConfig(t *testing.T) {
	cfg, err := parseSlipstreamConfig(`{"domain":"T.Example.COM","resolver":"1.1.1.1:53"}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Domain != "t.example.com" {
		t.Fatalf("domain = %q, want lower-cased", cfg.Domain)
	}
	if cfg.CongestionControl != "dcubic" || cfg.KeepAliveIntervalMs != 400 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}

	for _, bad := range []string{
		"",
		"{}",
		`{"domain":"t.example.com"}`,
		`{"resolver":"1.1.1.1:53"}`,
		"not json",
	} {
		if _, err := parseSlipstreamConfig(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestSlipstreamClientArgs(t *testing.T) {
	cfg, err := parseSlipstreamConfig(`{"domain":"t.example.com","resolver":"1.1.1.1:53","resolvers":["8.8.8.8:53","9.9.9.9:53"],"congestion_control":"bbr","keep_alive_interval_ms":800,"authoritative":"192.0.2.1:53"}`)
	if err != nil {
		t.Fatal(err)
	}
	args := slipstreamClientArgs(cfg)
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"--tcp-listen-host 127.0.0.1",
		"--tcp-listen-port 10808",
		"--domain t.example.com",
		"--resolver 1.1.1.1:53",
		"--resolver 8.8.8.8:53",
		"--resolver 9.9.9.9:53",
		"--authoritative 192.0.2.1:53",
		"--congestion-control bbr",
		"--keep-alive-interval 800",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q: %s", want, joined)
		}
	}
}

// startFakeSOCKS5 accepts one SOCKS5 CONNECT and echoes everything it receives.
func startFakeSOCKS5(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				hdr := make([]byte, 2)
				if _, err := io.ReadFull(c, hdr); err != nil {
					return
				}
				methods := make([]byte, int(hdr[1]))
				if _, err := io.ReadFull(c, methods); err != nil {
					return
				}
				_, _ = c.Write([]byte{0x05, 0x00})
				req := make([]byte, 4)
				if _, err := io.ReadFull(c, req); err != nil {
					return
				}
				switch req[3] {
				case 0x01:
					_, _ = io.ReadFull(c, make([]byte, 4+2))
				case 0x03:
					l := make([]byte, 1)
					_, _ = io.ReadFull(c, l)
					_, _ = io.ReadFull(c, make([]byte, int(l[0])+2))
				default:
					return
				}
				_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestLocalHTTPProxyBridgesCONNECTToSOCKS(t *testing.T) {
	socksAddr, stop := startFakeSOCKS5(t)
	defer stop()

	ln, err := startLocalHTTPProxy("127.0.0.1:0", socksAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("CONNECT example.com:443 HTTP/1.1\r\nHost: example.com\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	respLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(respLine, "200") {
		t.Fatalf("unexpected CONNECT response: %q", respLine)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(br, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatalf("echoed %q, want ping", buf)
	}
}

func TestLocalHTTPProxyBridgesPlainHTTP(t *testing.T) {
	socksAddr, stop := startFakeSOCKS5(t)
	defer stop()

	ln, err := startLocalHTTPProxy("127.0.0.1:0", socksAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("GET http://example.com/path?q=1 HTTP/1.1\r\nHost: example.com\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 0, 128)
	tmp := make([]byte, 128)
	for len(buf) < len("GET /path?q=1 HTTP/1.1\r\nHost: example.com\r\n\r\n") {
		n, err := conn.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			break
		}
	}
	got := string(buf)
	if !strings.HasPrefix(got, "GET /path?q=1 HTTP/1.1\r\n") {
		t.Fatalf("request line not rewritten to origin-form: %q", got)
	}
	if !strings.Contains(got, "Host: example.com") {
		t.Fatalf("headers lost in bridge: %q", got)
	}
}

func TestSplitHostPortDefault(t *testing.T) {
	host, port, err := splitHostPortDefault("example.com", 443)
	if err != nil || host != "example.com" || port != 443 {
		t.Fatalf("got %q %d %v", host, port, err)
	}
	host, port, err = splitHostPortDefault("example.com:8443", 443)
	if err != nil || host != "example.com" || port != 8443 {
		t.Fatalf("got %q %d %v", host, port, err)
	}
	if _, _, err := splitHostPortDefault("", 80); err == nil {
		t.Fatal("empty host must error")
	}
}
