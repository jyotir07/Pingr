package probe

import (
	"context"
	"fmt"
	"net"
	"time"
)

// DNS resolves host and reports how long resolution took. It returns an
// error only when the input is malformed; a failed resolution (NXDOMAIN,
// resolver timeouts) is reported in the Result.
func DNS(ctx context.Context, host string) (Result, error) {
	var res Result

	if host == "" {
		return res, fmt.Errorf("probe: empty host")
	}

	started := time.Now()
	_, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	res.Timing.DNSMs = msSince(started)
	res.Timing.TotalMs = msSince(started)
	if err != nil {
		res.Error = err.Error()
		return res, nil
	}
	res.OK = true
	return res, nil
}
