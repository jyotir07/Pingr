package probe

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"
)

// TCPOptions tweak how a TCP probe dials.
type TCPOptions struct {
	// DialContext overrides TCP dialing (including DNS resolution).
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
}

// TCP probes whether host:port accepts a TCP connection, reporting the
// connect time. It returns an error only when the input is malformed; a
// refused or timed-out dial is reported in the Result.
func TCP(ctx context.Context, host string, port int, opts ...TCPOptions) (Result, error) {
	var res Result

	if host == "" {
		return res, fmt.Errorf("probe: empty host")
	}
	if port < 1 || port > 65535 {
		return res, fmt.Errorf("probe: port %d out of range", port)
	}

	opt := TCPOptions{}
	if len(opts) > 0 {
		opt = opts[0]
	}

	started := time.Now()
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	var conn net.Conn
	var err error
	if opt.DialContext != nil {
		conn, err = opt.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		res.Error = err.Error()
		res.Timing.TotalMs = msSince(started)
		return res, nil
	}
	if err != nil {
		res.Error = err.Error()
		res.Timing.TotalMs = msSince(started)
		return res, nil
	}
	conn.Close()

	res.OK = true
	res.Timing.ConnectMs = msSince(started)
	res.Timing.TotalMs = msSince(started)
	return res, nil
}
