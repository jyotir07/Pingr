package coordinator

import (
	"context"
	"math"
	"sort"
	"sync"
	"time"
)

// Check is one per-region row of probe output, persisted after the probe
// completes.
type Check struct {
	URL      string
	URLHash  []byte
	Region   string
	OK       bool
	Status   int
	DNSMs    int64
	ConnectMs int64
	TLSMs    int64
	TTFBMs   int64
	TotalMs  int64
	Error    string
	TS       time.Time
}

// RegionStats is the rollup for one region over a window.
type RegionStats struct {
	Region    string  `json:"region"`
	Checks    int     `json:"checks"`
	OK        int     `json:"ok"`
	UptimePct float64 `json:"uptimePct"`
	P50Ms     int64   `json:"p50Ms"`
	P95Ms     int64   `json:"p95Ms"`
	P99Ms     int64   `json:"p99Ms"`

	totals []int64 // successful total_ms values; not serialized
}

// History is the response shape for GET /api/history.
type History struct {
	URL     string        `json:"url"`
	Window  string        `json:"window"`
	Checks  int           `json:"checks"`
	Regions []RegionStats `json:"regions"`
}

// Store persists per-region check results and answers history queries. Dev
// mode (PINGR_ENV=dev) uses MemoryStore; production uses PostgresStore when
// DATABASE_URL is set.
type Store interface {
	SaveCheck(ctx context.Context, c Check) error
	History(ctx context.Context, urlHash []byte, window time.Duration) (History, error)
	Close() error
}

// MemoryStore is the in-process fallback for dev. Data is lost on restart.
type MemoryStore struct {
	mu     sync.Mutex
	byHash map[string][]Check
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{byHash: make(map[string][]Check)}
}

func (m *MemoryStore) SaveCheck(_ context.Context, c Check) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.byHash[string(c.URLHash)] = append(m.byHash[string(c.URLHash)], c)
	return nil
}

func (m *MemoryStore) History(_ context.Context, urlHash []byte, window time.Duration) (History, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	since := time.Now().Add(-window)
	counts := make(map[string]*RegionStats)
	var order []string

	for _, c := range m.byHash[string(urlHash)] {
		if c.TS.Before(since) {
			continue
		}
		rs := counts[c.Region]
		if rs == nil {
			rs = &RegionStats{Region: c.Region}
			counts[c.Region] = rs
			order = append(order, c.Region)
		}
		rs.Checks++
		if c.OK {
			rs.OK++
			rs.totals = append(rs.totals, c.TotalMs)
		}
	}

	h := History{}
	for _, region := range order {
		rs := counts[region]
		if rs.Checks > 0 {
			rs.UptimePct = round2(100 * float64(rs.OK) / float64(rs.Checks))
		}
		rs.P50Ms, rs.P95Ms, rs.P99Ms = percentiles(rs.totals)
		h.Checks += rs.Checks
		h.Regions = append(h.Regions, *rs)
	}
	sort.Slice(h.Regions, func(i, j int) bool { return h.Regions[i].Region < h.Regions[j].Region })
	return h, nil
}

func (m *MemoryStore) Close() error { return nil }

// percentiles computes nearest-rank (percentile_disc-style) values. The input
// is not sorted.
func percentiles(totalMs []int64) (p50, p95, p99 int64) {
	if len(totalMs) == 0 {
		return 0, 0, 0
	}
	sorted := append([]int64(nil), totalMs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[nearestRank(len(sorted), 0.50)],
		sorted[nearestRank(len(sorted), 0.95)],
		sorted[nearestRank(len(sorted), 0.99)]
}

func nearestRank(n int, p float64) int {
	idx := int(math.Ceil(p*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return idx
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
