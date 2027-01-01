package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"nexvpn/internal/sysproc"
)

// BinaryInfo holds status of external core binaries
type BinaryInfo struct {
	Name        string `json:"name"`
	Filename    string `json:"filename"`
	Status      string `json:"status"` // installed, missing
	Path        string `json:"path"`
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
}

// githubMirrors expands a github URL into primary + Iran-friendly mirror URLs
func githubMirrors(primary string) string {
	if primary == "" {
		return ""
	}
	mirrors := []string{
		primary,
		"https://ghproxy.net/" + primary,
		"https://ghfast.top/" + primary,
		"https://mirror.ghproxy.com/" + primary,
	}
	return strings.Join(mirrors, ",")
}

// GetCoreDownloadURL returns official release URLs tailored to the current OS and CPU architecture
// Returns comma-separated list: primary + mirrors (for UpdateCoreEngineWithProgress to iterate)
func GetCoreDownloadURL(coreKey string) string {
	return coreDownloadURL(coreKey, runtime.GOOS, runtime.GOARCH)
}

// coreDownloadURL is the testable form of GetCoreDownloadURL: every platform
// decision is derived from its arguments instead of the host runtime.
func coreDownloadURL(coreKey, osName, arch string) string {
	var primary string
	switch coreKey {
	case "xray":
		switch {
		case osName == "windows" && arch == "amd64":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-64.zip"
		case osName == "windows" && arch == "386":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-32.zip"
		case osName == "windows" && arch == "arm64":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-arm64-v8a.zip"
		case osName == "linux" && arch == "amd64":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-linux-64.zip"
		case osName == "linux" && arch == "arm64":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-linux-arm64-v8a.zip"
		case osName == "darwin" && arch == "arm64":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-macos-arm64-v8a.zip"
		case osName == "darwin":
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-macos-64.zip"
		default:
			primary = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-64.zip"
		}
		return githubMirrors(primary)

	case "singbox":
		// Version-pinned on purpose: sing-box publishes no checksum sidecar, so
		// pinnedCoreHashes is the only integrity anchor. A "latest" URL would
		// make every pin go stale on the next upstream release and turn a
		// normal update into a refused install. Bump this constant and the
		// matching hashes in pinnedCoreHashes together.
		latestVer := singboxPinnedVersion
		ver := strings.TrimPrefix(latestVer, "v")
		switch {
		case osName == "windows" && arch == "amd64":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-windows-amd64.zip", latestVer, ver)
		case osName == "windows" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-windows-arm64.zip", latestVer, ver)
		case osName == "windows" && arch == "386":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-windows-386.zip", latestVer, ver)
		case osName == "linux" && arch == "amd64":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-linux-amd64.tar.gz", latestVer, ver)
		case osName == "linux" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-linux-arm64.tar.gz", latestVer, ver)
		case osName == "darwin" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-darwin-arm64.tar.gz", latestVer, ver)
		case osName == "darwin":
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-darwin-amd64.tar.gz", latestVer, ver)
		default:
			primary = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-windows-amd64.zip", latestVer, ver)
		}
		return githubMirrors(primary)

	case "geoip":
		primary = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
		return githubMirrors(primary)
	case "geosite":
		primary = "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat"
		return githubMirrors(primary)
	case "aether":
		switch {
		case osName == "windows" && arch == "amd64":
			primary = "https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-windows-x86_64.zip"
		case osName == "linux" && arch == "amd64":
			primary = "https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-linux-x86_64.tar.gz"
		case osName == "linux" && arch == "arm64":
			primary = "https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-linux-arm64.tar.gz"
		case osName == "darwin":
			primary = "https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-macos-x86_64.tar.gz"
		default:
			primary = "https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-windows-x86_64.zip"
		}
		return githubMirrors(primary)
	case "psiphon":
		switch {
		case osName == "windows":
			return "" // Bundled with installer - no separate download on Windows (psiphon.exe is included in bin/)
		case osName == "linux" && arch == "amd64":
			// Upstream's old v20230327 Linux release is gone (404). The
			// Psiphon-Labs binary repository still publishes a static console
			// client for linux-x86_64; pin the raw file to a specific commit so
			// it can never change under us, and pin its SHA-256 below.
			return "https://raw.githubusercontent.com/Psiphon-Labs/psiphon-tunnel-core-binaries/5ef8dc79dc7cb19b0db998bbe6c595e856f49439/linux/psiphon-tunnel-core-x86_64"
		default:
			// No official console binaries exist for macOS or Linux ARM.
			return ""
		}
	case "openvpn":
		// OpenVPN is Windows-only in this app (uses the wintun driver), and the
		// upstream portapps release no longer publishes a zip archive (the old
		// 2.5.8-19 URL now 404s), so there is nothing this downloader can
		// install. The app uses an existing OpenVPN installation in
		// "C:\Program Files\OpenVPN\bin" instead. Saying so here is better than
		// pointing at a dead URL.
		return ""
	case "masterdns":
		// Version-pinned release: the asset names carry the version tag and
		// ship no checksum sidecar, so pinnedCoreHashes is the only anchor.
		latestVer := "v2026.11.18.210322-7198b45"
		switch {
		case osName == "windows" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Windows_ARM64.zip", latestVer)
		case osName == "windows" && arch == "386":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Windows_X86.zip", latestVer)
		case osName == "windows":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Windows_AMD64.zip", latestVer)
		case osName == "linux" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Linux_ARM64.zip", latestVer)
		case osName == "linux":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Linux_AMD64.zip", latestVer)
		case osName == "darwin" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_MacOS_ARM64.zip", latestVer)
		case osName == "darwin":
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_MacOS_AMD64.zip", latestVer)
		default:
			primary = fmt.Sprintf("https://github.com/masterking32/MasterDnsVPN/releases/download/%s/MasterDnsVPN_Client_Windows_AMD64.zip", latestVer)
		}
		return githubMirrors(primary)
	case "slipstream":
		// Version-pinned: the upstream repository is archived, so "latest"
		// will never move and the pinned digests below stay valid.
		latestVer := "v0.1.1"
		switch {
		case osName == "windows" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-windows-arm64.zip", latestVer)
		case osName == "windows":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-windows-x86_64.zip", latestVer)
		case osName == "linux" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-linux-arm64.tar.gz", latestVer)
		case osName == "linux":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-linux-x86_64.tar.gz", latestVer)
		case osName == "darwin" && arch == "arm64":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-macos-arm64.tar.gz", latestVer)
		case osName == "darwin":
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-macos-x86_64.tar.gz", latestVer)
		default:
			primary = fmt.Sprintf("https://github.com/Mygod/slipstream-rust/releases/download/%s/slipstream-windows-x86_64.zip", latestVer)
		}
		return githubMirrors(primary)
	case "wintun":
		primary = "https://www.wintun.net/builds/wintun-0.14.1.zip"
		// wintun is small and rarely blocked, but add mirror via ghproxy if available
		return primary + "," + "https://ghproxy.net/" + primary
	}

	return ""
}

// DownloadProgressCallback reports progress during core binary downloads
type DownloadProgressCallback func(percent int, downloadedBytes int64, totalBytes int64, speedBytesPerSec int64, status string)

// CheckBinaries checks availability and versions of all core engines
func CheckBinaries() map[string]BinaryInfo {
	binaries := map[string]BinaryInfo{
		"xray": {
			Name:        "Xray-core (VLESS Reality, VMess, Trojan)",
			Filename:    exeName("xray"),
			DownloadURL: GetCoreDownloadURL("xray"),
		},
		"singbox": {
			Name:        "Sing-box Universal Engine (WARP, TUN, DPI Bypass)",
			Filename:    exeName("sing-box"),
			DownloadURL: GetCoreDownloadURL("singbox"),
		},
		"aether": {
			Name:        "Aether Evasion Engine (MASQUE, gool, scan modes)",
			Filename:    exeName("aether"),
			DownloadURL: GetCoreDownloadURL("aether"),
		},
		"psiphon": {
			Name:        "Psiphon Emergency Shield (psiphon-tunnel-core)",
			Filename:    exeName("psiphon"),
			DownloadURL: GetCoreDownloadURL("psiphon"),
		},
		"slipstream": {
			Name:        "Slipstream DNS Tunnel (QUIC-over-DNS)",
			Filename:    exeName("slipstream-client"),
			DownloadURL: GetCoreDownloadURL("slipstream"),
		},
		"masterdns": {
			Name:        "MasterDnsVPN Tunnel (ARQ over DNS)",
			Filename:    exeName("masterdnsvpn-client"),
			DownloadURL: GetCoreDownloadURL("masterdns"),
		},
		"geoip": {
			Name:        "GeoIP Routing Database (Country IPs)",
			Filename:    "geoip.dat",
			DownloadURL: GetCoreDownloadURL("geoip"),
		},
		"geosite": {
			Name:        "GeoSite Routing Database (Ads, Malware, Domains)",
			Filename:    "geosite.dat",
			DownloadURL: GetCoreDownloadURL("geosite"),
		},
	}

	if runtime.GOOS == "windows" {
		binaries["wireguard"] = BinaryInfo{
			Name:        "Wintun Kernel Network Adapter",
			Filename:    dllName("wintun"),
			DownloadURL: GetCoreDownloadURL("wintun"),
		}
		binaries["openvpn"] = BinaryInfo{
			Name:        "OpenVPN Native Client",
			Filename:    exeName("openvpn"),
			DownloadURL: GetCoreDownloadURL("openvpn"),
		}
	}
	// Remove openvpn entry on non-windows if it was added (openvpn is Windows-only portable)
	if runtime.GOOS != "windows" {
		delete(binaries, "openvpn")
	}

	execDir, _ := os.Executable()
	execFolder := filepath.Dir(execDir)
	cwd, _ := os.Getwd()

	searchPaths := []string{
		filepath.Join(execFolder, "bin"),
		filepath.Join(cwd, "bin"),
		filepath.Join(cwd, "build", "bin", "bin"),
		filepath.Join(cwd, "build", "bin"),
		filepath.Join(execFolder, "..", "bin"),
		execFolder,
		cwd,
	}

	for key, info := range binaries {
		foundPath := ""

		for _, folder := range searchPaths {
			target := filepath.Join(folder, info.Filename)
			if _, err := os.Stat(target); err == nil {
				foundPath = target
				break
			}
		}

		if foundPath == "" {
			if p, err := exec.LookPath(info.Filename); err == nil {
				foundPath = p
			}
		}

		if foundPath != "" {
			info.Status = "installed"
			info.Path = foundPath
			info.Version = queryCoreVersion(key, foundPath)
		} else {
			info.Status = "missing"
			info.Version = "Not Installed"
		}

		binaries[key] = info
	}

	return binaries
}

func queryCoreVersion(coreKey, binPath string) string {
	if coreKey == "wireguard" {
		return "v0.14.1 (Wintun Driver)"
	}
	if coreKey == "geoip" || coreKey == "geosite" {
		if info, err := os.Stat(binPath); err == nil {
			return info.ModTime().Format("2006-01-02")
		}
		return "Installed"
	}

	var cmd *exec.Cmd
	switch coreKey {
	case "singbox":
		cmd = exec.Command(binPath, "version")
	case "xray":
		cmd = exec.Command(binPath, "version")
	case "openvpn":
		cmd = exec.Command(binPath, "--version")
	case "psiphon":
		return "v2.0.40 (Console Core)"
	case "aether":
		return "v1.7.0 (MASQUE / Evasion)"
	case "slipstream":
		return "v0.1.1 (QUIC-over-DNS)"
	case "masterdns":
		return "v2026.11.18 (DNS ARQ)"
	default:
		return "Installed"
	}

	cmd.SysProcAttr = sysproc.HideWindowAttr()
	out, err := cmd.Output()
	if err != nil {
		return "Installed"
	}

	lines := strings.Split(string(out), "\n")
	if len(lines) > 0 {
		firstLine := strings.TrimSpace(lines[0])
		if len(firstLine) > 40 {
			return firstLine[:40]
		}
		return firstLine
	}
	return "Installed"
}

// UpdateCoreEngine downloads and hot-updates an engine binary (without progress callback)
func UpdateCoreEngine(coreKey string) (string, error) {
	return UpdateCoreEngineWithProgress(coreKey, nil)
}

func UpdateCoreEngineWithProgress(coreKey string, progressCb DownloadProgressCallback) (string, error) {
	urlStr := GetCoreDownloadURL(coreKey)
	if urlStr == "" {
		if coreKey == "psiphon" && runtime.GOOS == "windows" {
			return "", fmt.Errorf("psiphon is pre-installed on Windows and does not require separate download")
		}
		if coreKey == "openvpn" && runtime.GOOS != "windows" {
			return "", fmt.Errorf("openvpn is only supported on Windows")
		}
		return "", fmt.Errorf("download URL for %s is not available on this platform", coreKey)
	}

	urls := strings.Split(urlStr, ",")
	targetDir := getBinDirectory()
	_ = os.MkdirAll(targetDir, 0755)

	client := &http.Client{Timeout: 300 * time.Second}
	var resp *http.Response
	var err error
	var activeUrl string
	var lastErr string

	for idx, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if progressCb != nil {
			if idx == 0 {
				progressCb(0, 0, 0, 0, "Connecting to mirror server...")
			} else {
				progressCb(0, 0, 0, 0, fmt.Sprintf("Trying mirror %d...", idx+1))
			}
		}
		req, reqErr := http.NewRequest("GET", u, nil)
		if reqErr != nil {
			err = reqErr
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 NexVPN-Updater/1.3")
		req.Header.Set("Accept", "*/*")

		resp, err = client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			// Verify we got actual content, not a small HTML error page
			if resp.ContentLength > 0 && resp.ContentLength < 1024 && (strings.HasSuffix(u, ".zip") || strings.HasSuffix(u, ".tar.gz")) {
				// Suspiciously small for archive - likely error page
				bodyPeek := make([]byte, 512)
				n, _ := resp.Body.Read(bodyPeek)
				_ = resp.Body.Close()
				peekStr := strings.ToLower(string(bodyPeek[:n]))
				if strings.Contains(peekStr, "<html") || strings.Contains(peekStr, "not found") {
					lastErr = "server returned 404 (file not found)"
					continue
				}
				// Re-request if it was actually valid but small
				resp, err = client.Do(req)
				if err != nil || resp.StatusCode != http.StatusOK {
					if resp != nil {
						_ = resp.Body.Close()
					}
					lastErr = "downloaded file is invalid"
					continue
				}
			}
			activeUrl = u
			break
		}
		if err != nil {
			lastErr = err.Error()
		} else if resp != nil {
			lastErr = fmt.Sprintf("server returned %d", resp.StatusCode)
			_ = resp.Body.Close()
		}
	}

	if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
		if lastErr == "" && err != nil {
			lastErr = err.Error()
		}
		if lastErr == "" {
			lastErr = "failed to connect to any download mirror"
		}
		return "", fmt.Errorf("download of %s failed: %s", coreKey, lastErr)
	}
	defer func() { _ = resp.Body.Close() }()

	totalBytes := resp.ContentLength
	var downloaded int64
	var lastReport time.Time
	var lastDownloaded int64
	var buf [32 * 1024]byte
	var bodyBuffer bytes.Buffer

	startTime := time.Now()
	lastReport = startTime

	for {
		n, readErr := resp.Body.Read(buf[:])
		if n > 0 {
			bodyBuffer.Write(buf[:n])
			downloaded += int64(n)

			now := time.Now()
			if now.Sub(lastReport) >= 200*time.Millisecond || readErr == io.EOF {
				duration := now.Sub(lastReport).Seconds()
				var speed int64
				if duration > 0 {
					speed = int64(float64(downloaded-lastDownloaded) / duration)
				}
				percent := 0
				if totalBytes > 0 {
					percent = int((downloaded * 100) / totalBytes)
					if percent > 100 {
						percent = 100
					}
				}

				if progressCb != nil {
					progressCb(percent, downloaded, totalBytes, speed, "Downloading...")
				}
				lastReport = now
				lastDownloaded = downloaded
			}
		}

		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return "", fmt.Errorf("stream read error: %w", readErr)
		}
	}

	if progressCb != nil {
		progressCb(98, downloaded, totalBytes, 0, "Extracting...")
	}

	data := bodyBuffer.Bytes()
	if len(data) == 0 {
		return "", fmt.Errorf("downloaded file is empty - connection interrupted")
	}
	// Basic size sanity check (cores are at least 1MB)
	if len(data) < 100*1024 && (strings.HasSuffix(activeUrl, ".zip") || strings.HasSuffix(activeUrl, ".tar.gz")) {
		// Check if it's HTML error page
		if bytes.Contains(data[:min(512, len(data))], []byte("<html")) {
			return "", fmt.Errorf("server returned HTML error page instead of archive")
		}
	}

	// SHA-256 integrity verification — runs BEFORE anything touches disk.
	//
	// SECURITY: verification must precede extraction. Extracting first and
	// verifying after would leave a substituted (potentially malicious) core
	// installed on disk whenever the process died between the two steps —
	// defeating the whole digest design.
	//
	// The expected digest is never fetched from the mirror that served the
	// payload - a compromised mirror could otherwise serve both a tampered
	// archive and a matching hash file, defeating the check entirely. The
	// canonical (first) URL is used for the sidecar instead, and a locally
	// pinned digest takes precedence and fails closed.
	hash := sha256.Sum256(data)
	hashHex := hex.EncodeToString(hash[:])
	canonicalURL, _ := splitMirrors(GetCoreDownloadURL(coreKey))
	if verr := verifyDownloadedArchive(data, canonicalURL); verr != nil {
		if verr == errChecksumUnavailable {
			// SECURITY: no digest could be obtained. Historically this was a
			// silent "proceed with a warning", which let a malicious mirror
			// substitute an arbitrary binary whenever upstream published no
			// .sha256 sidecar. It is now gated:
			//   * If the artefact is pinned in pinnedCoreHashes the check above
			//     would already have run, so reaching here means it is UNPINNED.
			//   * Unless the user has explicitly opted into unverified
			//     downloads, refuse. A failed update is recoverable; running an
			//     attacker-supplied proxy core is not.
			if !allowUnverifiedCoreDownloads() {
				return "", fmt.Errorf(
					"refusing to install %s: no trusted SHA-256 digest is available "+
						"(upstream published no sidecar and the artefact is not pinned). "+
						"Pin the digest in pinnedCoreHashes or enable unverified downloads explicitly",
					coreKey)
			}
			if progressCb != nil {
				progressCb(99, downloaded, totalBytes, 0,
					"Warning: operating in unverified mode - integrity could NOT be confirmed")
			}
		} else {
			return "", fmt.Errorf("checksum verification failed: %w", verr)
		}
	}

	// Verified — only now write to disk.
	if err := func() error {
		if strings.HasSuffix(activeUrl, ".zip") {
			return extractZip(data, targetDir, coreKey)
		} else if strings.HasSuffix(activeUrl, ".tar.gz") || strings.HasSuffix(activeUrl, ".tgz") {
			return extractTarGz(data, targetDir, coreKey)
		}
		// Direct file (psiphon binary)
		dest := filepath.Join(targetDir, exeName(coreKey))
		if werr := os.WriteFile(dest, data, 0755); werr != nil {
			return werr
		}
		if info, statErr := os.Stat(dest); statErr != nil || info.Size() == 0 {
			return fmt.Errorf("file is empty after writing to disk")
		}
		return nil
	}(); err != nil {
		return "", fmt.Errorf("failed to extract %s: %w", coreKey, err)
	}

	if progressCb != nil {
		progressCb(100, downloaded, totalBytes, 0, "Complete")
	}

	return fmt.Sprintf("%s updated successfully (SHA256: %s...)", coreKey, hashHex[:12]), nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// errChecksumUnavailable signals that no upstream checksum could be obtained for a
// downloaded artefact, so its integrity could not be verified at all.
var errChecksumUnavailable = fmt.Errorf("no published checksum available")

// pinnedCoreHashes maps a canonical download URL to the SHA-256 digest of the
// archive it serves. When an entry is present, the download MUST match it.
//
// Populate this map for every core version a release ships. It is the only
// mechanism that makes the update path resistant to a malicious or compromised
// mirror, because the expected digest never travels over the network.
//
// Run `sha256sum <archive>` on an artefact downloaded from the official upstream
// release page and paste the result here.
//
// NOTE for URL schemes that serve "latest": a pinned digest goes stale the
// moment upstream publishes a new release. verifyDownloadedArchive handles that
// case by falling back to the upstream-published sidecar (see fetchSidecarSHA256)
// before declaring a mismatch, so a genuine new release still installs while a
// tampered mirror payload does not.
var pinnedCoreHashes = map[string]string{
	// sing-box v1.14.0 — publishes NO checksum sidecar (.sha256/.dgst/.sha256sum
	// all 404), so these pins are the only integrity anchors, for every
	// platform the downloader serves.
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-windows-amd64.zip":   "3ffb56267da14e287be48bd10cf7e6505260125bad940b75101fbb4d5d58e5d6",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-windows-arm64.zip":   "f58dff882b2feb022da8de41943804b38681ecab5e1f490f23602fc37e9d5dd4",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-windows-386.zip":     "4029547987ecd23efc551d65ea086714a2191415175201782c427048cc8615c6",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-linux-amd64.tar.gz":  "2375de6999f4f56ab46b4fc5ddf26a6aba1d3e61a0f4e7ddec2f4690457d5f63",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-linux-arm64.tar.gz":  "04d9b40bc98dc55b6f509ce3292145c65478f65866bea64826ebb2f382385088",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-darwin-amd64.tar.gz": "6cf26fc3501f3117cf781e9405cf5338f60add6da5affae39421af6800ebbcb4",
	"https://github.com/SagerNet/sing-box/releases/download/v1.14.0/sing-box-1.14.0-darwin-arm64.tar.gz": "a150c94012ff768b7261939cd236b9c8554127f45137230295d23a5660225cc9",

	// Xray-core v26.3.27 (the "latest" URL served this archive on 2026-10-21).
	// Xray publishes a .dgst sidecar, so future upstream releases verify
	// through fetchSidecarSHA256 even after this pin goes stale.
	"https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-64.zip": "d004c39288ce9ada487c6f398c7c545f7d749e44bdfdd59dbc9f865afba4e1ad",

	// Aether v1.7.0 — version-pinned and sidecar-less, same reasoning.
	"https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-windows-x86_64.zip":  "a33ad33b0563630765fc7d765da74c4f2b638b3ed161e87432ab592e944e6c65",
	"https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-linux-x86_64.tar.gz": "49b0a13a2c26d2fb331a8309d17d354a9a49d6b020fb26450ce93374caa15d6e",
	"https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-linux-arm64.tar.gz":  "ca142390a44bb1069210e926e3c9369a7b5a12ce20834c0c9b8a15ada05877af",
	"https://github.com/CluvexStudio/Aether/releases/download/v1.7.0/aether-macos-x86_64.tar.gz": "27af650e022539f715fcfc02cfb3bb5b526f07b2411d183b97f4cb3cd4d1e77b",

	// MasterDnsVPN v2026.11.18 — archive names carry the release tag and the
	// project publishes no sidecar, so these pins are the integrity anchor.
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_Windows_AMD64.zip": "168b6a3f88d49b7bb4856069c95cf2c487637e4123526a616f28e7958ea315ad",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_Windows_ARM64.zip": "e4e5e18b3b0d85eaeb11d06789d500d2bc015bf0481658445de0e06df5d05ffa",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_Windows_X86.zip":   "5dd5aaf92b19dda3a0538c3aec5a8f316f036143cf81411d3c7a9bb82ec4f4a9",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_Linux_AMD64.zip":   "af45909481dad215eb670e2d3119599c39908b38555004b5f9ef47a2acce64d3",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_Linux_ARM64.zip":   "60a6a93249c6bef916d498238ecb73f202a614df4b7256401187e7401e01e09c",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_MacOS_AMD64.zip":   "47fb8eedb98f3c1caa4f427571243a42062b42ae690ea67c4a7104a69d19cfd7",
	"https://github.com/masterking32/MasterDnsVPN/releases/download/v2026.11.18.210322-7198b45/MasterDnsVPN_Client_MacOS_ARM64.zip":   "1ac9c2ab9897c06beb4e13991c9318135b8cdafefe49e876bd6a48722a1cce88",

	// Psiphon console client, linux-x86_64 — pinned to the exact commit in the
	// Psiphon-Labs binary repository (no release asset or sidecar exists).
	"https://raw.githubusercontent.com/Psiphon-Labs/psiphon-tunnel-core-binaries/5ef8dc79dc7cb19b0db998bbe6c595e856f49439/linux/psiphon-tunnel-core-x86_64": "1bc1bffba94284562e3387e45be184ccfc9edbd753da6f9d058d4c9c167e3cfb",

	// Slipstream v0.1.1 — pinned because the repository is archived and the
	// release assets also carry .sha256 sidecars, so verification works both
	// offline (pins) and after the sidecar check (online).
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-windows-x86_64.zip":  "7efc45bafab08aebacba10aa19562793de29dcd67e89f75ce8a3942b8da1e59e",
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-windows-arm64.zip":   "bfb36b6cf7b87601906e0c6e2c26429cbb10a9b0b7b4bf21caa3531a8ad17235",
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-linux-x86_64.tar.gz": "5572d407d685a4a87e4de5a7121566d48ac719068e50ad69705793dc6d9ff682",
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-linux-arm64.tar.gz":  "4220db98c49617c8453514afe6ea7455ccc6f31aad14f206643e9d81cd9b7e31",
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-macos-x86_64.tar.gz": "6e348795a8afbdec141b56c3126cecdedc16c7d88d2894c09d9c2488570276ad",
	"https://github.com/Mygod/slipstream-rust/releases/download/v0.1.1/slipstream-macos-arm64.tar.gz":  "ca48e23090575d4170dea79a077f2c9680d91de9cf5d57e5a666e5d658c1466d",

	// Wintun 0.14.1 driver archive, version-pinned.
	"https://www.wintun.net/builds/wintun-0.14.1.zip": "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51",
}

// allowUnverifiedDownloads is the process-wide escape hatch for installing a
// core archive that has no trusted digest. It is off by default and must be
// flipped deliberately (see SetAllowUnverifiedCoreDownloads), so an ordinary
// update can never silently install a substitutable binary.
var (
	allowUnverifiedMu      sync.RWMutex
	allowUnverifiedEnabled bool
)

// SetAllowUnverifiedCoreDownloads opts in (or out of) installing core archives
// whose SHA-256 could not be checked against a pinned or upstream-published
// digest.
//
// This exists for the rare upstream that ships no checksum at all. Callers must
// surface the choice to the user; enabling it means the update path is no longer
// resistant to a compromised mirror.
func SetAllowUnverifiedCoreDownloads(enabled bool) {
	allowUnverifiedMu.Lock()
	allowUnverifiedEnabled = enabled
	allowUnverifiedMu.Unlock()
}

func allowUnverifiedCoreDownloads() bool {
	allowUnverifiedMu.RLock()
	defer allowUnverifiedMu.RUnlock()
	return allowUnverifiedEnabled
}

// splitMirrors splits a comma-separated download list into its canonical (first)
// URL and the remaining mirror URLs.
func splitMirrors(raw string) (canonical string, mirrors []string) {
	parts := strings.Split(raw, ",")
	if len(parts) == 0 {
		return "", nil
	}
	canonical = strings.TrimSpace(parts[0])
	for _, p := range parts[1:] {
		if m := strings.TrimSpace(p); m != "" {
			mirrors = append(mirrors, m)
		}
	}
	return canonical, mirrors
}

// fetchSidecarSHA256 fetches a checksum sidecar published next to the archive
// (canonical URL only) and returns the first 64-character hex digest found.
//
// Upstreams are not consistent about the sidecar format, so both the common
// filename variants and both layouts are handled:
//
//	Xray (XTLS):    "<url>.zip.dgst"      →  "SHA2-256= d004c392…"
//	some projects:  "<url>.zip.sha256"    →  "d004c392…  xray.zip"
//
// The whole body is scanned for the first 64-char hex token, which covers both.
func fetchSidecarSHA256(baseURL string) (string, bool) {
	client := &http.Client{Timeout: 10 * time.Second}
	for _, suffix := range []string{".sha256", ".sha256sum", ".sha256.txt", ".dgst"} {
		resp, err := client.Get(baseURL + suffix)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || readErr != nil {
			continue
		}
		for _, field := range strings.Fields(string(body)) {
			candidate := strings.ToLower(strings.Trim(field, "="))
			if len(candidate) == 64 && isHexString(candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

// isHexString reports whether s consists solely of hexadecimal characters.
func isHexString(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// verifyDownloadedArchive verifies the SHA-256 digest of a downloaded core archive.
//
// Verification order:
//  1. A sidecar digest published by upstream, fetched from canonicalURL (never
//     from the mirror that served the payload, which would defeat the purpose of
//     the check). This is tried first because release URLs that serve "latest"
//     legitimately change content on every upstream release, so a pinned digest
//     for such a URL is expected to go stale.
//  2. A digest pinned in pinnedCoreHashes for canonicalURL - authoritative and
//     offline; the only anchor for upstreams that publish no sidecar.
//  3. If neither exists, errChecksumUnavailable is returned so the caller can warn
//     the user instead of silently pretending the download was verified.
//
// A sidecar that exists but disagrees with the download is tampering, and a pin
// that disagrees while no sidecar can vouch for the change is treated as
// tampering too - neither falls through to the other check as a second chance.
func verifyDownloadedArchive(data []byte, canonicalURL string) error {
	hash := sha256.Sum256(data)
	actual := hex.EncodeToString(hash[:])

	// 1. Upstream-published sidecar, canonical origin only.
	if canonicalURL != "" {
		if expected, ok := fetchSidecarSHA256(canonicalURL); ok {
			if !strings.EqualFold(expected, actual) {
				return fmt.Errorf("SHA256 mismatch against upstream-published digest: expected %s, got %s (first 12 hex shown)", expected[:12], actual[:12])
			}
			return nil
		}
	}

	// 2. Pinned digest (authoritative, offline).
	if pinned, ok := pinnedCoreHashes[canonicalURL]; ok && strings.TrimSpace(pinned) != "" {
		if !strings.EqualFold(strings.TrimSpace(pinned), actual) {
			return fmt.Errorf("SHA256 mismatch against pinned digest: expected %s, got %s (first 12 hex shown)", pinned[:12], actual[:12])
		}
		return nil
	}

	// 3. Nothing to verify against.
	return errChecksumUnavailable
}

// geoAssetDigests caches the SHA-256 digests GitHub publishes for the assets
// of the v2ray-rules-dat release that is currently "latest".
var (
	geoDigestOnce sync.Once
	geoDigests    map[string]string
)

// fetchGeoAssetDigests reads the latest release metadata from the GitHub API.
// GitHub publishes a "sha256:..." digest per uploaded asset, which is the only
// upstream-published hash for these files — they ship no .sha256 sidecar.
func fetchGeoAssetDigests() map[string]string {
	geoDigestOnce.Do(func() {
		client := &http.Client{Timeout: 8 * time.Second}
		req, err := http.NewRequest("GET", "https://api.github.com/repos/Loyalsoldier/v2ray-rules-dat/releases/latest", nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", "NexVPN")
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return
		}
		var release struct {
			Assets []struct {
				Name   string `json:"name"`
				Digest string `json:"digest"`
			} `json:"assets"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
			return
		}
		geoDigests = make(map[string]string, len(release.Assets))
		for _, a := range release.Assets {
			if d := strings.TrimPrefix(a.Digest, "sha256:"); d != "" && d != a.Digest {
				geoDigests[a.Name] = d
			}
		}
	})
	return geoDigests
}

// verifyGeoAsset checks a downloaded geo database against the upstream digest.
// Returns errChecksumUnavailable when upstream publishes no digest (the caller
// decides whether an unverified copy from a mirror is acceptable).
func verifyGeoAsset(data []byte, filename string) error {
	return verifyGeoAssetWithDigests(fetchGeoAssetDigests(), data, filename)
}

// verifyGeoAssetWithDigests is the pure verification step, separated for tests.
func verifyGeoAssetWithDigests(digests map[string]string, data []byte, filename string) error {
	expected, ok := digests[filename]
	if !ok || expected == "" {
		return errChecksumUnavailable
	}
	sum := sha256.Sum256(data)
	if actual := hex.EncodeToString(sum[:]); !strings.EqualFold(actual, expected) {
		return fmt.Errorf("SHA256 mismatch for %s: expected %s, got %s", filename, expected[:12], actual[:12])
	}
	return nil
}

// UpdateGeoData downloads and updates GeoIP and GeoSite routing databases
// Fixed: uses tmp file + atomic rename, proper Body.Close, and size validation
func UpdateGeoData() (string, error) {
	binDir := getBinDirectory()
	_ = os.MkdirAll(binDir, 0755)

	client := &http.Client{Timeout: 60 * time.Second}

	for _, key := range []string{"geoip", "geosite"} {
		filename := "geoip.dat"
		if key == "geosite" {
			filename = "geosite.dat"
		}
		urls := strings.Split(GetCoreDownloadURL(key), ",")
		var success bool
		for _, u := range urls {
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			resp, err := client.Get(u)
			if err != nil {
				continue
			}
			if resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				continue
			}
			targetPath := filepath.Join(binDir, filename)
			tmpPath := targetPath + ".download"
			out, err := os.Create(tmpPath)
			if err != nil {
				_ = resp.Body.Close()
				continue
			}
			_, copyErr := io.Copy(out, resp.Body)
			_ = out.Close()
			_ = resp.Body.Close()
			if copyErr != nil {
				_ = os.Remove(tmpPath)
				continue
			}
			if info, err := os.Stat(tmpPath); err != nil || info.Size() < 100*1024 {
				_ = os.Remove(tmpPath)
				continue
			}
			data, readErr := os.ReadFile(tmpPath)
			if readErr != nil {
				_ = os.Remove(tmpPath)
				continue
			}
			if verr := verifyGeoAsset(data, filename); verr != nil {
				if verr != errChecksumUnavailable {
					_ = os.Remove(tmpPath)
					continue
				}
				// No upstream digest available: a GitHub-hosted copy is still
				// TLS-authenticated, but a mirror's payload must not be trusted
				// unless the user explicitly opted into unverified downloads.
				canonical := strings.TrimSpace(strings.Split(GetCoreDownloadURL(key), ",")[0])
				if u != canonical && !allowUnverifiedCoreDownloads() {
					_ = os.Remove(tmpPath)
					continue
				}
			}
			// Never os.Remove(targetPath) before renaming: a failed rename would
			// then destroy the existing good database. Keep the previous file as
			// a .bak, swap atomically, restore on any failure.
			bakPath := targetPath + ".bak"
			hadExisting := false
			if _, err := os.Stat(targetPath); err == nil {
				if err := os.Rename(targetPath, bakPath); err != nil {
					_ = os.Remove(tmpPath)
					continue
				}
				hadExisting = true
			}
			if err := os.Rename(tmpPath, targetPath); err != nil {
				if hadExisting {
					_ = os.Rename(bakPath, targetPath) // restore previous good file
				}
				_ = os.Remove(tmpPath)
				continue
			}
			if hadExisting {
				_ = os.Remove(bakPath)
			}
			success = true
			break
		}
		if !success {
			// keep old file if download failed
			continue
		}
	}

	if _, err := os.Stat(filepath.Join(binDir, "geoip.dat")); err != nil {
		return "", fmt.Errorf("geoip.dat update failed: %w", err)
	}
	if _, err := os.Stat(filepath.Join(binDir, "geosite.dat")); err != nil {
		return "", fmt.Errorf("geosite.dat update failed: %w", err)
	}
	return "GeoIP and GeoSite routing rules updated successfully!", nil
}

func getBinDirectory() string {
	execDir, _ := os.Executable()
	baseDir := filepath.Dir(execDir)

	// Installation-relative only. Writing core binaries into a directory
	// derived from the current working directory let a shortcut started from
	// Downloads decide where an executable is installed.
	candidates := []string{
		filepath.Join(baseDir, "bin", "bin"),
		filepath.Join(baseDir, "bin"),
		filepath.Join(baseDir, "..", "bin"),
		filepath.Join(baseDir, "..", "..", "bin"),
	}

	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}

	return filepath.Join(baseDir, "bin")
}

func extractZip(data []byte, targetDir, coreKey string) error {
	const maxArchiveFiles = 128
	const maxExtractedBytes = 512 << 20
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}

	targetExe := exeName(coreKey)
	if coreKey == "singbox" {
		targetExe = exeName("sing-box")
	}
	if coreKey == "slipstream" {
		targetExe = exeName("slipstream-client")
	}

	extracted := 0
	var extractedBytes int64
	for _, file := range reader.File {
		if extracted >= maxArchiveFiles || file.UncompressedSize64 > uint64(maxExtractedBytes) || extractedBytes+int64(file.UncompressedSize64) > maxExtractedBytes {
			return fmt.Errorf("archive exceeds extraction safety limits")
		}
		if file.Mode()&os.ModeSymlink != 0 || file.FileInfo().IsDir() {
			continue
		}
		baseName := filepath.Base(file.Name)
		shouldExtract := false
		// Core binaries: match exact exe name
		if strings.EqualFold(baseName, targetExe) || strings.EqualFold(baseName, "geoip.dat") || strings.EqualFold(baseName, "geosite.dat") {
			shouldExtract = true
		}
		// OpenVPN portable: extract dlls and openvpn.exe together (needs libcrypto/ssl)
		if coreKey == "openvpn" {
			lower := strings.ToLower(baseName)
			if lower == "openvpn.exe" || strings.HasPrefix(lower, "libcrypto") || strings.HasPrefix(lower, "libssl") || strings.HasPrefix(lower, "libpkcs11") {
				shouldExtract = true
			}
		}
		// Wintun: extract dll
		if coreKey == "wintun" && strings.EqualFold(baseName, "wintun.dll") {
			shouldExtract = true
		}
		// MasterDnsVPN ships its client with the release version baked into
		// the file name, so match by prefix and install under the fixed name
		// the adapter looks for.
		destName := baseName
		if coreKey == "masterdns" && isMasterDNSClientArchiveName(baseName) {
			shouldExtract = true
			destName = exeName("masterdnsvpn-client")
		}
		if !shouldExtract {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			continue
		}
		destPath := filepath.Join(targetDir, destName)
		tmpPath := destPath + ".download"
		out, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
		if err != nil {
			_ = rc.Close()
			continue
		}
		written, copyErr := io.CopyN(out, rc, int64(file.UncompressedSize64)+1)
		_ = out.Close()
		if copyErr != nil && copyErr != io.EOF {
			_ = rc.Close()
			_ = os.Remove(tmpPath)
			continue
		}
		if written > int64(file.UncompressedSize64) {
			_ = rc.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("archive entry exceeded declared size")
		}
		extractedBytes += written
		_ = rc.Close()
		_ = os.Chmod(tmpPath, 0755)
		if err := safeReplaceFile(tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			continue
		}
		extracted++
	}
	if extracted == 0 {
		return fmt.Errorf("file %s not found in archive or could not be extracted", targetExe)
	}
	return nil
}

func safeReplaceFile(tmpPath, destPath string) error {
	// Attempt direct rename
	if err := os.Rename(tmpPath, destPath); err == nil {
		return nil
	}
	// Try removing destination if exists
	_ = os.Remove(destPath)
	if err := os.Rename(tmpPath, destPath); err == nil {
		return nil
	}
	// Windows file locking fallback: rename destination to .old and place new file
	oldPath := destPath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(destPath, oldPath); err == nil {
		if err := os.Rename(tmpPath, destPath); err == nil {
			_ = os.Remove(oldPath)
			return nil
		}
	}
	return os.Rename(tmpPath, destPath)
}

func extractTarGz(data []byte, targetDir, coreKey string) error {
	const maxArchiveFiles = 128
	const maxExtractedBytes = 512 << 20
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	targetExe := exeName(coreKey)
	extractedFiles := 0
	var extractedBytes int64
	found := false
	if coreKey == "singbox" {
		targetExe = exeName("sing-box")
	}
	if coreKey == "slipstream" {
		targetExe = exeName("slipstream-client")
	}

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		if extractedFiles >= maxArchiveFiles || header.Size < 0 || header.Size > maxExtractedBytes || extractedBytes+header.Size > maxExtractedBytes {
			return fmt.Errorf("archive exceeds extraction safety limits")
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		baseName := filepath.Base(header.Name)
		if !strings.EqualFold(baseName, targetExe) {
			continue
		}
		destPath := filepath.Join(targetDir, baseName)
		tmpPath := destPath + ".download"
		out, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
		if err != nil {
			return err
		}
		written, copyErr := io.CopyN(out, tr, header.Size+1)
		_ = out.Close()
		if copyErr != nil && copyErr != io.EOF {
			_ = os.Remove(tmpPath)
			return copyErr
		}
		if written > header.Size {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("archive entry exceeded declared size")
		}
		_ = os.Chmod(tmpPath, 0755)
		if err := safeReplaceFile(tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		extractedBytes += written
		extractedFiles++
		found = true
	}
	if !found {
		return fmt.Errorf("file %s not found in archive", targetExe)
	}
	return nil
}

// isMasterDNSClientArchiveName matches the versioned client binary inside the
// MasterDnsVPN release archive (e.g. MasterDnsVPN_Client_Windows_AMD64_v...exe).
func isMasterDNSClientArchiveName(baseName string) bool {
	lower := strings.ToLower(baseName)
	return strings.HasPrefix(lower, "masterdnsvpn_client_") || strings.HasPrefix(lower, "masterdnsvpn-client")
}

func exeName(name string) string {
	if name == "geoip" {
		return "geoip.dat"
	}
	if name == "geosite" {
		return "geosite.dat"
	}
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func dllName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".dll"
	}
	if runtime.GOOS == "darwin" {
		return "lib" + name + ".dylib"
	}
	return "lib" + name + ".so"
}

// singboxPinnedVersion is the sing-box release this build downloads and has
// pinned digests for. Bump together with pinnedCoreHashes.
const singboxPinnedVersion = "v1.14.0"
