package netinfo

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// LanIP finds the current LAN IPv4 address of this machine.
// It avoids Tailscale (100.64/10, point-to-point) and virtual bridge interfaces
// (docker0, br-*, virbr*) so offline fallbacks never pick a non-LAN IP.
func LanIP() (string, error) {
	// Prefer the interface that carries the default IPv4 route (works without internet
	// as long as the interface still has its local route/address).
	if ifaceName := defaultRouteIface(); ifaceName != "" {
		if ip := ifaceIPv4(ifaceName, true); ip != "" {
			return ip, nil
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if ip := ifaceIPv4(iface.Name, true); ip != "" {
			return ip, nil
		}
	}
	return "", fmt.Errorf("no LAN IPv4 address found (connect to Wi-Fi/LAN or pass --lan-ip)")
}

func defaultRouteIface() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	bestIface := ""
	bestMetric := int(^uint(0) >> 1)
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if i == 0 { // header
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 7 || fields[1] != "00000000" {
			continue
		}
		flags, _ := strconv.ParseUint(fields[3], 16, 32)
		if flags&0x1 == 0 { // IFF_UP / RTF_UP
			continue
		}
		metric, _ := strconv.Atoi(fields[6])
		if metric < bestMetric {
			bestMetric = metric
			bestIface = fields[0]
		}
	}
	return bestIface
}

func isSkippableIface(name string, flags net.Flags) bool {
	if flags&net.FlagUp == 0 || flags&net.FlagLoopback != 0 || flags&net.FlagPointToPoint != 0 {
		return true
	}
	for _, prefix := range []string{"docker", "br-", "virbr", "veth", "tailscale", "tun", "tap"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func ifaceIPv4(name string, skipVirtual bool) string {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return ""
	}
	if skipVirtual && isSkippableIface(name, iface.Flags) {
		return ""
	}
	if !skipVirtual && iface.Flags&(net.FlagUp|net.FlagLoopback) != net.FlagUp {
		return ""
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		ip := addrIP(addr)
		if ip == nil || ip.To4() == nil || ip.IsLoopback() {
			continue
		}
		ip4 := ip.To4()
		// Skip CGNAT (100.64.0.0/10, e.g. Tailscale IPs) and link-local (169.254/16).
		if ip4[0] == 100 && (ip4[1]&0xc0) == 64 {
			continue
		}
		if ip4[0] == 169 && ip4[1] == 254 {
			continue
		}
		return ip4.String()
	}
	return ""
}

// HasIP reports whether ip is currently assigned to an up, non-loopback interface.
func HasIP(ip string) bool {
	want := net.ParseIP(strings.TrimSpace(ip))
	if want == nil || want.To4() == nil {
		return false
	}
	want4 := want.To4()
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			got := addrIP(addr)
			if got != nil && got.To4() != nil && got.To4().Equal(want4) {
				return true
			}
		}
	}
	return false
}

func addrIP(addr net.Addr) net.IP {
	switch v := addr.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	default:
		return nil
	}
}

type tsStatus struct {
	Self struct {
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
	} `json:"Self"`
}

func TailscaleDNSName() (string, error) {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return "", fmt.Errorf("tailscale status: %w", err)
	}
	var status tsStatus
	if err := json.Unmarshal(out, &status); err != nil {
		return "", fmt.Errorf("parse tailscale status: %w", err)
	}
	name := strings.TrimSuffix(strings.TrimSpace(status.Self.DNSName), ".")
	if name == "" {
		return "", fmt.Errorf("tailscale DNS name not found (is tailscale up?)")
	}
	return name, nil
}
