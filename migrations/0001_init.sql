-- Pingr schema v1. Append-only per-region check results.
CREATE TABLE IF NOT EXISTS checks (
  id          BIGSERIAL PRIMARY KEY,
  url         TEXT        NOT NULL,
  url_hash    BYTEA       NOT NULL,        -- sha256(url) for indexed lookup
  region      TEXT        NOT NULL,        -- iad/ams/sin
  ok          BOOLEAN     NOT NULL,
  status      INT,
  dns_ms      INT,
  connect_ms  INT,
  tls_ms      INT,
  ttfb_ms     INT,
  total_ms    INT,
  error       TEXT,
  ts          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS checks_url_ts ON checks (url_hash, ts DESC);
CREATE INDEX IF NOT EXISTS checks_ts     ON checks (ts DESC);
