package parser

import "testing"

func TestHasAmneziaWGParameters(t *testing.T) {
	plain := "[Interface]\nPrivateKey = abc\n[Peer]\nEndpoint = 1.2.3.4:51820\n"
	if HasAmneziaWGParameters(plain) {
		t.Fatal("plain WireGuard config must not be detected as AmneziaWG")
	}
	amz := "[Interface]\nPrivateKey = abc\nJc = 4\nH1 = 1234\n"
	if !HasAmneziaWGParameters(amz) {
		t.Fatal("AmneziaWG keys must be detected")
	}
}
