//go:build linux

package protocols

import (
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
)

func ensureAmneziaWintunPath() error { return nil }

const amneziaRoutingTable = "51820"
const amneziaFwmark = "51820"

func amneziaSetupInterface(iface string, addrs []string, mtu int, endpointHost string) error {
	for _, a := range addrs {
		ip, _, err := net.ParseCIDR(a)
		if err != nil {
			continue
		}
		family := "-4"
		if ip.To4() == nil {
			family = "-6"
		}
		cmd := exec.Command("ip", family, "addr", "add", a, "dev", iface)
		PrepareHiddenCmd(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("add address %s: %v (%s)", a, err, strings.TrimSpace(string(out)))
		}
	}
	link := exec.Command("ip", "link", "set", "dev", iface, "mtu", strconv.Itoa(mtu), "up")
	PrepareHiddenCmd(link)
	if out, err := link.CombinedOutput(); err != nil {
		return fmt.Errorf("link up: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	// wg-quick-style policy routing: the encrypted packets carry fwmark 51820
	// and are routed by the main table; everything else goes through the tunnel.
	for _, args := range [][]string{
		{"-4", "route", "add", "default", "dev", iface, "table", amneziaRoutingTable},
		{"-4", "rule", "add", "not", "fwmark", amneziaFwmark, "table", amneziaRoutingTable},
		{"-4", "rule", "add", "table", "main", "suppress_prefixlength", "0"},
	} {
		cmd := exec.Command("ip", args...)
		PrepareHiddenCmd(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ip %s: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	_ = endpointHost
	return nil
}

func amneziaTeardownInterface(iface string, endpointHost string) {
	for _, args := range [][]string{
		{"-4", "rule", "del", "table", "main", "suppress_prefixlength", "0"},
		{"-4", "rule", "del", "not", "fwmark", amneziaFwmark, "table", amneziaRoutingTable},
		{"-4", "route", "del", "default", "dev", iface, "table", amneziaRoutingTable},
	} {
		cmd := exec.Command("ip", args...)
		PrepareHiddenCmd(cmd)
		_ = cmd.Run()
	}
	_ = endpointHost
}
