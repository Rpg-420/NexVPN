//go:build windows

package protocols

import (
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// ensureAmneziaWintunPath makes the bundled wintun.dll discoverable before the
// amneziawg-go tun package calls LoadLibrary("wintun.dll").
func ensureAmneziaWintunPath() error {
	path, err := FindBinary("wintun.dll")
	if err != nil {
		return fmt.Errorf("wintun.dll not found; install the Wintun driver from Settings first: %w", err)
	}
	return windows.SetDllDirectory(filepath.Dir(path))
}

func prefixToMask(prefix int) string {
	if prefix < 0 || prefix > 32 {
		prefix = 32
	}
	mask := uint32(0xffffffff) << uint(32-prefix)
	return fmt.Sprintf("%d.%d.%d.%d", byte(mask>>24), byte(mask>>16), byte(mask>>8), byte(mask))
}

// defaultGateway returns the current IPv4 default gateway, used to keep the
// encrypted WireGuard packets out of the tunnel they are establishing.
func defaultGateway() string {
	ps := `(
		Get-NetRoute -DestinationPrefix '0.0.0.0/0' |
		Where-Object { $_.NextHop -ne '0.0.0.0' } |
		Sort-Object RouteMetric |
		Select-Object -First 1
	).NextHop`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	PrepareHiddenCmd(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	gw := strings.TrimSpace(string(out))
	if net.ParseIP(gw) == nil {
		return ""
	}
	return gw
}

func amneziaSetupInterface(iface string, addrs []string, mtu int, endpointHost string) error {
	var ipv4 []string
	for _, a := range addrs {
		ip, ipNet, err := net.ParseCIDR(a)
		if err != nil || ip.To4() == nil {
			continue
		}
		prefix, _ := ipNet.Mask.Size()
		ipv4 = append(ipv4, ip.String()+"|"+prefixToMask(prefix))
	}
	if len(ipv4) == 0 {
		return fmt.Errorf("no IPv4 address in AmneziaWG config")
	}

	first := strings.SplitN(ipv4[0], "|", 2)
	cmd := exec.Command("netsh", "interface", "ipv4", "set", "address",
		"name="+iface, "source=static", "address="+first[0], "mask="+first[1], "gateway=none")
	PrepareHiddenCmd(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("set address: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	if gw := defaultGateway(); gw != "" && endpointHost != "" {
		if ip := net.ParseIP(endpointHost); ip != nil && ip.To4() != nil {
			route := exec.Command("route", "add", ip.String(), "mask", "255.255.255.255", gw, "metric", "1")
			PrepareHiddenCmd(route)
			if out, err := route.CombinedOutput(); err != nil {
				return fmt.Errorf("endpoint bypass route: %v (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}

	def := exec.Command("netsh", "interface", "ipv4", "add", "route",
		"prefix=0.0.0.0/0", "interface="+iface, "metric=5", "store=active")
	PrepareHiddenCmd(def)
	if out, err := def.CombinedOutput(); err != nil {
		return fmt.Errorf("default route: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func amneziaTeardownInterface(iface string, endpointHost string) {
	def := exec.Command("netsh", "interface", "ipv4", "delete", "route",
		"prefix=0.0.0.0/0", "interface="+iface)
	PrepareHiddenCmd(def)
	_ = def.Run()
	if endpointHost != "" {
		if ip := net.ParseIP(endpointHost); ip != nil && ip.To4() != nil {
			del := exec.Command("route", "delete", ip.String())
			PrepareHiddenCmd(del)
			_ = del.Run()
		}
	}
}
