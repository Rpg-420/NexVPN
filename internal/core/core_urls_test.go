package core

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// Every sing-box archive URL the downloader can produce must have a pinned
// digest: sing-box publishes no checksum sidecar, so an unpinned URL is an
// install that can never succeed (or, worse, one that would have to be
// silently accepted unverified).
func TestSingBoxDownloadURLsArePinned(t *testing.T) {
	platforms := []struct{ goos, goarch string }{
		{"windows", "amd64"},
		{"windows", "arm64"},
		{"windows", "386"},
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
	}
	for _, p := range platforms {
		raw := coreDownloadURL("singbox", p.goos, p.goarch)
		canonical, _ := splitMirrors(raw)
		if canonical == "" {
			t.Errorf("%s/%s: no sing-box download URL", p.goos, p.goarch)
			continue
		}
		pin, ok := pinnedCoreHashes[canonical]
		if !ok || len(pin) != 64 {
			t.Errorf("%s/%s: URL %s has no SHA-256 pin", p.goos, p.goarch, canonical)
		}
	}
}

// The openvpn-portable release URL used to be dead (its old "pin" was the
// SHA-256 of the "Not Found" error body). The downloader must report the core
// as unavailable instead of pointing at it.
func TestOpenVPNDownloadIsUnavailable(t *testing.T) {
	if got := coreDownloadURL("openvpn", "windows", "amd64"); got != "" {
		t.Fatalf("openvpn URL = %q, want empty (no upstream archive available)", got)
	}
}

func TestVerifyGeoAssetWithDigests(t *testing.T) {
	payload := []byte("geoip-database-bytes")
	sum := sha256.Sum256(payload)
	good := hex.EncodeToString(sum[:])

	if err := verifyGeoAssetWithDigests(map[string]string{"geoip.dat": good}, payload, "geoip.dat"); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}
	if err := verifyGeoAssetWithDigests(map[string]string{"geoip.dat": "00" + good[2:]}, payload, "geoip.dat"); err == nil {
		t.Fatal("mismatched digest must be rejected")
	}
	if err := verifyGeoAssetWithDigests(map[string]string{}, payload, "geoip.dat"); err != errChecksumUnavailable {
		t.Fatalf("missing digest error = %v, want errChecksumUnavailable", err)
	}
}
