package protocols

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"nexvpn/internal/sysproc"
)

// FindFreePort checks if the preferredPort is available; if not, returns the next available free port
func FindFreePort(preferredPort int) int {
	if preferredPort <= 0 {
		preferredPort = 10808
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort))
	if err == nil {
		_ = ln.Close()
		return preferredPort
	}
	for port := preferredPort + 1; port < preferredPort+200; port++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = ln.Close()
			return port
		}
	}
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		addr := ln.Addr().(*net.TCPAddr)
		_ = ln.Close()
		return addr.Port
	}
	return preferredPort
}

type LoggerFunc func(level, message, source string)

// validateCoreConfig runs the core's own config checker (`sing-box check` /
// `xray -test`) before the tunnel is launched.
//
// The generated configs are built from user-supplied profiles and subscription
// nodes, so a malformed field used to surface only as "core exited with status
// 1" after a full start attempt. The checker turns that into the exact line the
// core objects to, before any TUN adapter, proxy or firewall rule is touched.
func validateCoreConfig(ctx context.Context, bin string, args []string, env []string) error {
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, bin, args...)
	cmd.Env = env
	PrepareHiddenCmd(cmd)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(stripCoreANSI(string(out)))
	if len(msg) > 800 {
		msg = msg[:800] + "..."
	}
	if msg == "" {
		return fmt.Errorf("config check failed: %w", err)
	}
	return errors.New(msg)
}

// PrepareHiddenCmd ensures that on Windows no console / CMD window ever pops up
func PrepareHiddenCmd(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = sysproc.HideWindowAttr()
	return cmd
}

// KillProcessTree terminates a process tree without popping any CMD window.
//
// It returns an error when the process survives, so a caller that is about to
// report "stopped" can check instead of assuming. Callers that only want the
// best-effort kill may ignore the result.
func KillProcessTree(pid int) error {
	return sysproc.KillProcessTree(pid)
}

// findBinary is an internal alias for FindBinary
func findBinary(name string) (string, error) {
	return FindBinary(name)
}

// FindBinary locates the path to a binary across standard application search folders
func FindBinary(name string) (string, error) {
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name = name + ".exe"
	}

	execDir, _ := os.Executable()
	execFolder := filepath.Dir(execDir)

	// Only installation-relative locations are searched. The working directory
	// and PATH are deliberately excluded: the app runs elevated on Windows, and
	// launching it from an untrusted folder (Downloads, a USB stick) used to
	// let a planted sing-box.exe or xray.exe win the lookup.
	searchFolders := []string{
		filepath.Join(execFolder, "bin", "bin"),
		filepath.Join(execFolder, "bin"),
		filepath.Join(execFolder, "..", "bin"),
		filepath.Join(execFolder, "..", "..", "bin"),
		execFolder,
		`C:\Program Files\OpenVPN\bin`,
		`C:\Program Files (x86)\OpenVPN\bin`,
		`C:\Program Files\Sing-box`,
		`C:\Program Files\Xray`,
	}

	for _, folder := range searchFolders {
		target := filepath.Join(folder, name)
		if abs, err := filepath.Abs(target); err == nil {
			if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
				return abs, nil
			}
		}
	}

	return "", fmt.Errorf("binary %s not found in any search path", name)
}

// hasNetCap checks if a binary has CAP_NET_ADMIN capabilities
func hasNetCap(binPath string) bool {
	if runtime.GOOS != "linux" {
		return false
	}

	getcapBin, err := exec.LookPath("getcap")
	if err != nil {
		if _, errSbin := os.Stat("/sbin/getcap"); errSbin == nil {
			getcapBin = "/sbin/getcap"
		} else if _, errUsrSbin := os.Stat("/usr/sbin/getcap"); errUsrSbin == nil {
			getcapBin = "/usr/sbin/getcap"
		} else {
			return false
		}
	}

	out, err := exec.Command(getcapBin, binPath).Output()
	if err != nil {
		return false
	}
	outStr := string(out)
	return strings.Contains(outStr, "cap_net_admin") || strings.Contains(outStr, "CAP_NET_ADMIN")
}
