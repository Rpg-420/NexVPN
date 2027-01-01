//go:build !windows && !linux

package protocols

import "fmt"

func ensureAmneziaWintunPath() error { return nil }

func amneziaSetupInterface(iface string, addrs []string, mtu int, endpointHost string) error {
	return fmt.Errorf("AmneziaWG interface routing is not implemented on this platform")
}

func amneziaTeardownInterface(iface string, endpointHost string) {}
