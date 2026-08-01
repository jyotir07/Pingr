package ssrf

import "net/netip"

// blockedNetworks are the ranges an anonymous user can never point a probe
// at: private (RFC 1918 + CGNAT), loopback, link-local, metadata, and
// unspecified/reserved. The IPv4-mapped v6 range is kept even though
// IsBlocked unmaps such addresses first — defense in depth.
var blockedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("::ffff:0:0/96"),
}

// IsBlocked reports whether ip falls in a range an anonymous probe must never
// reach. IPv4-mapped addresses are unmapped first so the embedded v4 address
// is checked against the v4 ranges.
func IsBlocked(ip netip.Addr) bool {
	if ip.Is4In6() {
		ip = ip.Unmap()
	}
	for _, p := range blockedNetworks {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
