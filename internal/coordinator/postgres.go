package coordinator

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists Check rows to Postgres and answers history queries
// with SQL rollups. Created only when DATABASE_URL is set; connections are
// pooled and reused across requests.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore connects and verifies the database is reachable. A failure
// here is fatal: silently falling back to memory would lose probe history.
func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create pg pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return &PostgresStore{pool: pool}, nil
}

func (p *PostgresStore) SaveCheck(ctx context.Context, c Check) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO checks (url, url_hash, region, ok, status, dns_ms, connect_ms, tls_ms, ttfb_ms, total_ms, error, ts)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		c.URL, c.URLHash, c.Region, c.OK, c.Status,
		c.DNSMs, c.ConnectMs, c.TLSMs, c.TTFBMs, c.TotalMs,
		c.Error, c.TS)
	return err
}

const historyQuery = `
	SELECT region,
	       COUNT(*)::int,
	       COUNT(*) FILTER (WHERE ok)::int,
	       ROUND(100.0 * COUNT(*) FILTER (WHERE ok) / NULLIF(COUNT(*), 0), 2)::float8,
	       COALESCE(PERCENTILE_DISC(0.5)  WITHIN GROUP (ORDER BY total_ms) FILTER (WHERE ok), 0)::bigint,
	       COALESCE(PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY total_ms) FILTER (WHERE ok), 0)::bigint,
	       COALESCE(PERCENTILE_DISC(0.99) WITHIN GROUP (ORDER BY total_ms) FILTER (WHERE ok), 0)::bigint
	FROM checks
	WHERE url_hash = $1 AND ts > now() - make_interval(secs => $2)
	GROUP BY region
	ORDER BY region`

func (p *PostgresStore) History(ctx context.Context, urlHash []byte, window time.Duration) (History, error) {
	rows, err := p.pool.Query(ctx, historyQuery, urlHash, window.Seconds())
	if err != nil {
		return History{}, fmt.Errorf("history query: %w", err)
	}
	defer rows.Close()

	h := History{}
	for rows.Next() {
		var rs RegionStats
		if err := rows.Scan(&rs.Region, &rs.Checks, &rs.OK, &rs.UptimePct,
			&rs.P50Ms, &rs.P95Ms, &rs.P99Ms); err != nil {
			return History{}, fmt.Errorf("history scan: %w", err)
		}
		h.Checks += rs.Checks
		h.Regions = append(h.Regions, rs)
	}
	if err := rows.Err(); err != nil {
		return History{}, fmt.Errorf("history rows: %w", err)
	}
	return h, nil
}

func (p *PostgresStore) Close() error {
	p.pool.Close()
	return nil
}
