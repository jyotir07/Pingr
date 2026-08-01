package ssrf

import (
	"net/netip"
	"testing"
)

func TestIsBlocked(t *testing.T) {
	blocked := []string{
		"0.0.0.1",
		"10.0.0.5",
		"100.64.0.1",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.5",
		"172.31.255.255",
		"192.168.1.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
	}
	for _, s := range blocked {
		if !IsBlocked(netip.MustParseAddr(s)) {
			t.Errorf("IsBlocked(%s) = false, want true", s)
		}
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"172.32.0.1",
		"192.0.2.1",
		"2001:4860:4860::8888",
		"2606:2800:220:1:248:1893:25c8:1946",
	}
	for _, s := range allowed {
		if IsBlocked(netip.MustParseAddr(s)) {
			t.Errorf("IsBlocked(%s) = true, want false", s)
		}
	}
}
