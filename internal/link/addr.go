package link

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// tailnet is the range Tailscale (and any other carrier-grade NAT) hands out.
var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// skipInterfaces are virtual networks that end inside this machine.
var skipInterfaces = []string{"vethernet", "docker", "br-", "veth", "virbr", "vmnet", "virtualbox", "vmware", "podman", "lxc"}

// LocalAddresses lists where another machine may reach this one, best first:
// Tailscale addresses, which work from anywhere, then the home network.
func LocalAddresses(port int) []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []netip.Addr
	for _, in := range ifs {
		name := strings.ToLower(in.Name)
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 ||
			slices.ContainsFunc(skipInterfaces, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				ips = append(ips, p.Addr().Unmap())
			}
		}
	}
	return rankAddresses(ips, port)
}

// Adapter names the network adapter that has ip, "" when none has.
func Adapter(ip string) string {
	ifs, _ := net.Interfaces()
	for _, in := range ifs {
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.String() == ip {
				return in.Name
			}
		}
	}
	return ""
}

// rankAddresses keeps the IPv4 addresses worth handing out. IPv6 is left out:
// home routers renew those addresses, and every network here has IPv4 as well.
func rankAddresses(ips []netip.Addr, port int) []string {
	var out []netip.Addr
	for _, ip := range ips {
		if ip.Is4() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !slices.Contains(out, ip) {
			out = append(out, ip)
		}
	}
	rank := func(ip netip.Addr) int {
		switch {
		case tailnet.Contains(ip):
			return 0
		case ip.IsPrivate():
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b netip.Addr) int { return rank(a) - rank(b) })
	list := make([]string, len(out))
	for i, ip := range out {
		list[i] = net.JoinHostPort(ip.String(), strconv.Itoa(port))
	}
	return list
}

// withPort completes an address typed by hand.
func withPort(addr string) string {
	addr = strings.TrimSpace(addr)
	for _, p := range []string{"https://", "http://"} {
		addr = strings.TrimPrefix(addr, p)
	}
	addr = strings.TrimRight(addr, "/")
	if addr == "" {
		return ""
	}
	if h, p, err := net.SplitHostPort(addr); err == nil && h != "" && p != "" {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), strconv.Itoa(DefaultPort))
}
