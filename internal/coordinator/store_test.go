package coordinator

import (
	"context"
	"testing"
	"time"
)

func TestMemoryStoreHistory(t *testing.T) {
	m := NewMemoryStore()
	now := time.Now()
	hash := []byte("hash")

	save := func(region string, ok bool, totalMs int64, ts time.Time) {
		if err := m.SaveCheck(context.Background(), Check{
			URLHash: hash, Region: region, OK: ok, TotalMs: totalMs, TS: ts,
		}); err != nil {
			t.Fatalf("save: %v", err)
		}
	}

	// iad: two ok (100, 200ms) and one failure.
	save("iad", true, 100, now)
	save("iad", true, 200, now)
	save("iad", false, 0, now)
	// ams: one ok.
	save("ams", true, 300, now)
	// Outside the 24h window: must be filtered out.
	save("iad", true, 9999, now.Add(-48*time.Hour))

	h, err := m.History(context.Background(), hash, 24*time.Hour)
	if err != nil {
		t.Fatalf("history: %v", err)
	}

	if h.Checks != 4 {
		t.Fatalf("checks = %d, want 4", h.Checks)
	}
	if len(h.Regions) != 2 {
		t.Fatalf("regions = %d, want 2", len(h.Regions))
	}
	byRegion := make(map[string]RegionStats)
	for _, rs := range h.Regions {
		byRegion[rs.Region] = rs
	}
	iad, ok := byRegion["iad"]
	if !ok {
		t.Fatalf("missing iad rollup: %+v", h.Regions)
	}
	ams, ok := byRegion["ams"]
	if !ok {
		t.Fatalf("missing ams rollup: %+v", h.Regions)
	}
	if iad.Checks != 3 || iad.OK != 2 {
		t.Errorf("iad checks/ok = %d/%d, want 3/2", iad.Checks, iad.OK)
	}
	if iad.UptimePct != 66.67 {
		t.Errorf("iad uptime = %.2f, want 66.67", iad.UptimePct)
	}
	// Nearest-rank over [100, 200]: p50=100, p95=p99=200.
	if iad.P50Ms != 100 || iad.P95Ms != 200 || iad.P99Ms != 200 {
		t.Errorf("iad percentiles = %d/%d/%d, want 100/200/200", iad.P50Ms, iad.P95Ms, iad.P99Ms)
	}
	if ams.UptimePct != 100 || ams.P50Ms != 300 || ams.P95Ms != 300 || ams.P99Ms != 300 {
		t.Errorf("ams = %.0f/%d/%d/%d, want 100 uptime and 300/300/300", ams.UptimePct, ams.P50Ms, ams.P95Ms, ams.P99Ms)
	}
}

func TestMemoryStoreHistoryUnknownURL(t *testing.T) {
	m := NewMemoryStore()
	h, err := m.History(context.Background(), []byte("nope"), 24*time.Hour)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if h.Checks != 0 || len(h.Regions) != 0 {
		t.Fatalf("unknown url returned checks=%d regions=%d, want empty", h.Checks, len(h.Regions))
	}
}
