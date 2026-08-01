package ssrf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
)

// Validate applies the pre-DNS checks: scheme allow-list and rejection of
// literal IP hosts in blocked ranges. It returns the parsed URL or an error
// describing why the target is not probeable.
func Validate(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("ssrf: invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("ssrf: scheme %q is not allowed", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("ssrf: url has no host")
	}
	if ip, err := netip.ParseAddr(host); err == nil && IsBlocked(ip) {
		return nil, fmt.Errorf("ssrf: IP %s is in a blocked range", ip)
	}
	return u, nil
}

// ResolveAndCheck resolves the URL's hostname ourselves and rejects the
// target if any resolved address is in a blocked range. This is the layer
// that catches hostnames like "localhost" or "metadata.google.internal".
func ResolveAndCheck(ctx context.Context, u *url.URL) ([]netip.Addr, error) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return nil, fmt.Errorf("ssrf: resolve %s: %w", u.Hostname(), err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("ssrf: %s resolved to no addresses", u.Hostname())
	}
	for _, ip := range addrs {
		if IsBlocked(ip) {
			return nil, fmt.Errorf("ssrf: %s resolved to blocked IP %s", u.Hostname(), ip)
		}
	}
	return addrs, nil
}

// CheckRedirectTarget re-runs the full validation (scheme, literal IP, and
// DNS) on a redirect hop so following a redirect can never lead somewhere a
// direct probe could not.
func CheckRedirectTarget(ctx context.Context, rawURL string) error {
	u, err := Validate(rawURL)
	if err != nil {
		return err
	}
	if _, err := ResolveAndCheck(ctx, u); err != nil {
		return err
	}
	return nil
}
