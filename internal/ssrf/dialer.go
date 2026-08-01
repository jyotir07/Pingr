package ssrf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// DialContext is a dial function that resolves the target, rejects any
// blocked address, and connects to the validated address directly. Pinning
// the connection to the address we validated is what defeats DNS rebinding:
// the hostname cannot be re-resolved to a private address after validation.
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	dial := func(ip netip.Addr) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		if IsBlocked(ip) {
			return nil, fmt.Errorf("ssrf: dial refused: %s is in a blocked range", ip)
		}
		return dial(ip)
	}

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("ssrf: dial refused: %s resolved to no addresses", host)
	}
	for _, ip := range addrs {
		if IsBlocked(ip) {
			return nil, fmt.Errorf("ssrf: dial refused: %s resolved to blocked IP %s", host, ip)
		}
	}
	return dial(addrs[0])
}

// SafeHTTPClient returns an *http.Client that dials through the SSRF guard,
// enforces a strict timeout, and re-validates every redirect hop. Callers
// must still cap response-body reads with io.LimitReader.
func SafeHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       DialContext,
			ForceAttemptHTTP2: true,
			IdleConnTimeout:   90 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("ssrf: too many redirects")
			}
			return CheckRedirectTarget(req.Context(), req.URL.String())
		},
	}
}
