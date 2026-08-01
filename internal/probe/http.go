package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"time"
)

const (
	defaultMaxResponseBytes = 1 << 20
	maxRedirects            = 5
)

// HTTPOptions tweak how an HTTP probe runs. The zero value is fine for most
// callers; workers pass DialContext so the SSRF dial-time guard still applies
// to every connection the probe makes.
type HTTPOptions struct {
	// DialContext overrides TCP dialing (including DNS resolution). If nil,
	// the probe dials directly.
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	// MaxResponseBytes caps the response body. Defaults to 1 MiB.
	MaxResponseBytes int64
}

// HTTP probes target with an HTTP GET and captures a full timing breakdown
// (DNS, TCP connect, TLS handshake, TTFB, total) via httptrace. It returns
// an error only when the URL is malformed or the scheme is unsupported;
// every network outcome is reported in the Result.
func HTTP(ctx context.Context, target string, opts ...HTTPOptions) (Result, error) {
	var res Result

	u, err := url.Parse(target)
	if err != nil {
		return res, fmt.Errorf("probe: invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return res, fmt.Errorf("probe: unsupported scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return res, errors.New("probe: missing host")
	}

	opt := HTTPOptions{}
	if len(opts) > 0 {
		opt = opts[0]
	}
	maxBody := opt.MaxResponseBytes
	if maxBody <= 0 {
		maxBody = defaultMaxResponseBytes
	}

	var t Timing
	started := time.Now()
	var dnsStart, connectStart, tlsStart time.Time

	trace := &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { dnsStart = time.Now() },
		DNSDone:              func(httptrace.DNSDoneInfo) { t.DNSMs = msSince(dnsStart) },
		ConnectStart:         func(string, string) { connectStart = time.Now() },
		ConnectDone:          func(string, string, error) { t.ConnectMs = msSince(connectStart) },
		TLSHandshakeStart:    func() { tlsStart = time.Now() },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { t.TLSMs = msSince(tlsStart) },
		GotFirstResponseByte: func() { t.TTFBMs = msSince(started) },
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return res, fmt.Errorf("probe: build request: %w", err)
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

	// Proxy is nil on purpose: an HTTP(S)_PROXY env var could route probes
	// through an internal proxy, which is exactly the SSRF surface we want
	// workers to avoid.
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           opt.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("probe: too many redirects")
			}
			return nil
		},
	}

	resp, err := client.Do(req)
	if resp != nil {
		res.Status = resp.StatusCode
		n, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody+1))
		resp.Body.Close()
		if readErr != nil && err == nil {
			err = readErr
		}
		if n > maxBody {
			err = errors.New("probe: response body too large")
		}
	}
	if err != nil {
		res.Error = err.Error()
	} else {
		// A response of any status means the target is reachable; the status
		// code is reported separately so callers can judge severity.
		res.OK = true
	}
	t.TotalMs = msSince(started)
	res.Timing = t
	return res, nil
}

func msSince(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return time.Since(t).Milliseconds()
}
