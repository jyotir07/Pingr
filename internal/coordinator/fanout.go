package coordinator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/jyotir07/pingr/internal/probe"

	"golang.org/x/sync/errgroup"
)

// ProbeRequest is what the coordinator sends each worker over the private
// network.
type ProbeRequest struct {
	URL       string `json:"url"`
	TimeoutMs int64  `json:"timeoutMs"`
}

// Aggregate is the rolled-up view of one multi-region probe.
type Aggregate struct {
	OKCount int   `json:"okCount"`
	Regions int   `json:"regions"`
	P95Ms   int64 `json:"p95Ms"`
}

// fanout sends the probe to every worker in parallel, bounded by the per-call
// timeout. onResult is invoked (concurrently) as each worker reports so
// results can stream to subscribers as they land. A worker that is
// unreachable or returns garbage is recorded as a failed result rather than
// failing the whole probe, so one slow region never blocks aggregation.
func fanout(ctx context.Context, workers []string, target string, timeout time.Duration, onResult func(probe.Result)) ([]probe.Result, Aggregate) {
	results := make([]probe.Result, len(workers))

	g, gctx := errgroup.WithContext(ctx)
	for i, w := range workers {
		i, w := i, w
		g.Go(func() error {
			res := callWorker(gctx, w, target, timeout)
			results[i] = res
			if onResult != nil {
				onResult(res)
			}
			return nil
		})
	}
	g.Wait()

	return results, aggregate(results)
}

func callWorker(ctx context.Context, workerURL, target string, timeout time.Duration) probe.Result {
	res := probe.Result{OK: false, Region: regionLabel(workerURL)}

	body, err := json.Marshal(ProbeRequest{URL: target, TimeoutMs: timeout.Milliseconds()})
	if err != nil {
		res.Error = err.Error()
		return res
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(workerURL, "/")+"/probe", bytes.NewReader(body))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("worker returned HTTP %d", resp.StatusCode)
		return res
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		res.Error = fmt.Sprintf("invalid worker response: %v", err)
	}
	return res
}

// regionLabel is a best-effort label used when a worker is unreachable and
// cannot report its own region. For iad.pingr-worker.internal it yields
// "iad".
func regionLabel(workerURL string) string {
	u, err := url.Parse(workerURL)
	if err != nil || u.Hostname() == "" {
		return workerURL
	}
	return strings.SplitN(u.Hostname(), ".", 2)[0]
}

func aggregate(results []probe.Result) Aggregate {
	var agg Aggregate
	var totalMs []int64
	for _, r := range results {
		if r.OK {
			agg.OKCount++
			totalMs = append(totalMs, r.Timing.TotalMs)
		}
	}
	agg.Regions = len(results)
	if len(totalMs) > 0 {
		sort.Slice(totalMs, func(i, j int) bool { return totalMs[i] < totalMs[j] })
		idx := int(math.Ceil(0.95*float64(len(totalMs)))) - 1
		agg.P95Ms = totalMs[idx]
	}
	return agg
}
