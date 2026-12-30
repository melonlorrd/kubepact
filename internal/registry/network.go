package registry

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"
)

var reserved = func() []netip.Prefix {
	var out []netip.Prefix
	for _, block := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 2001::/23 2001:db8::/32 2002::/16 3fff::/20") {
		out = append(out, netip.MustParsePrefix(block))
	}
	return out
}()

func publicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" {
		return false
	}
	if addr.Is6() && addr.As16()[0]>>5 != 1 {
		return false
	}
	for _, p := range reserved {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// Check every DNS answer and connect by IP, retaining the original TLS server name.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" || !strings.ContainsAny(host, ".:") {
		return nil, Unreachable
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, Unreachable
	}
	for _, a := range addrs {
		if !publicAddress(a) {
			return nil, Unreachable
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	for _, a := range addrs {
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, Unreachable
}
