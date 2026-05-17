# Pingr — Distributed Multi-Region Uptime Monitor

> A self-built, distributed uptime monitoring platform. Anyone can paste a URL
> and watch it get probed live from workers running on three continents.
> No signup required.

**Live demo:** `https://pingr.dev` *(replace with your deployed URL)*
**Repo:** `https://github.com/jyotir07/pingr` *(replace with your repo URL)*

---

## 1. Why this project exists

Most portfolio projects are CRUD apps with a nice UI. This one is deliberately
the opposite: the UI is thin, and the interesting work is underneath —
protocol-level network probing, concurrent fan-out, multi-region deployment,
and a hardened public endpoint that strangers are allowed to point at arbitrary
URLs without turning the server into an attack tool.

The single sentence that should land in an interview: *"I built a distributed
system that lets anonymous users safely trigger network probes from three
continents, and I threat-modeled the abuse surface before writing the feature."*

---

## 2. What it does (user-visible)

- Visitor opens the site, types any URL, hits "Probe".
- The request fans out to probe workers in the US, EU, and Asia.
- Each region reports back independently: HTTP status, and a full timing
  breakdown (DNS resolution, TCP connect, TLS handshake, time-to-first-byte,
  total).
- Results stream into the browser live over WebSockets — the visitor watches
  each region land, and sees the latency difference between continents.
- Recent history (24h / 7d / 30d) with rolled-up uptime % and p50/p95/p99
  latency, backed by a time-series store.
- A shareable status-page view.

---

## 3. Architecture

```
Browser (Next.js)
      |
      v
Coordinator (Go)  -- validates URL, fans out, aggregates, serves WebSocket
   /     |     \
  v      v      v
Worker  Worker  Worker        (Go, deployed in US / EU / Asia on Fly.io)
  |      |      |
  +------+------+
         |
         v
  Target website (the user's own site) — probed from each region independently

Coordinator also writes to:
  - PostgreSQL (Neon)  -> time-series check results, history queries
  - Redis (Upstash)    -> per-IP rate limiting, distributed lock, backoff
```

**Component responsibilities**

| Component | Responsibility |
|---|---|
| Browser (Next.js, Vercel) | URL input, live results card per region, history view, status page |
| Coordinator (Go, Fly.io) | URL validation + SSRF defense, concurrent fan-out, result aggregation, WebSocket streaming, persistence |
| Workers (Go, Fly.io ×3 regions) | Protocol-level probes (HTTP/TCP/DNS), report structured timing results back to the coordinator over Fly private network |
| PostgreSQL (Neon) | Append-only time-series of check results; powers history + percentile queries |
| Redis (Upstash) | Token-bucket rate limiting per IP, distributed lock so one URL isn't hammered by concurrent visitors, exponential backoff state |

---

## 4. Tech stack

- **Language:** Go (coordinator + workers), TypeScript (frontend)
- **Real-time:** WebSockets (`nhooyr.io/websocket` or `gorilla/websocket`)
- **Concurrency:** `errgroup` for fan-out with context cancellation
- **Frontend:** Next.js (Vercel free tier)
- **DB:** PostgreSQL on Neon (free tier)
- **Cache/coordination:** Redis on Upstash (free tier)
- **Deploy:** Docker + Fly.io (free tier, multi-region)
- **Domain:** cheap `.dev` (~$10/yr) or free `*.vercel.app`

All hosting tiers above are free for a portfolio-scale project.

---

## 5. 14-day build plan

### Days 1–3 — Core probing engine (Go)

Build the probe library first; it is the technical heart of the project.

- HTTP(S) check: status code plus full timing breakdown (DNS, TCP connect,
  TLS handshake, TTFB, total) using `httptrace`.
- Raw TCP port check via `net.Dialer` with a context deadline.
- DNS resolution timing.
- ICMP echo via raw sockets *(stretch — see cut list)*.
- Wrap every probe with context timeouts and a structured result type.
- Table-driven tests against known-good and known-bad endpoints.

**Done when:** `probe.HTTP(ctx, url)` returns a populated timing struct and
tests are green.

### Days 4–5 — Coordinator + SSRF defense

- Go HTTP server accepting a target URL.
- Concurrent fan-out to all workers using `errgroup`.
- **SSRF defense (see Section 6 — do not skip):**
  - Reject non-HTTP(S) schemes.
  - Resolve DNS yourself, then reject if the resolved IP is in a private /
    loopback / link-local / metadata range (defends DNS rebinding).
  - Re-validate the IP actually connected to, not just the hostname.
  - Enforce strict total timeout and a response-size cap.

**Done when:** a request for `http://169.254.169.254/` or
`http://localhost/` is rejected before any worker is contacted.

### Days 6–7 — Real-time layer

- WebSocket endpoint. Browser connects, sends a URL, receives a stream of
  per-region results as each worker reports, then a final aggregate.
- Connection lifecycle: ping/pong keepalive, graceful client disconnect,
  server-side timeout.

**Done when:** opening the WS in a browser console streams JSON results.

### Days 8–9 — Multi-region deployment (Fly.io)

This is the distributed-systems proof.

- Dockerize coordinator and worker.
- Deploy coordinator in one region; deploy identical workers in 2–3 Fly
  regions (e.g. `iad` US, `ams` EU, `sin` Singapore).
- Workers reach the coordinator (or vice versa) over Fly's private
  `.internal` network.

**Done when:** one probe genuinely runs from three continents and the
latency differences are visible in the response.

### Days 10–11 — Persistence + history

- PostgreSQL (Neon): append every check result as a time-series row.
- History endpoints: 24h / 7d / 30d with uptime % and p50/p95/p99 latency.
- Redis (Upstash): token-bucket rate limit per IP; distributed lock so the
  same URL isn't probed redundantly by concurrent visitors.

**Done when:** history endpoint returns rolled-up stats and a 4th rapid
request from the same IP is rate-limited.

### Days 12–14 — Frontend + polish

- Next.js single input, one live results card per region (status, latency
  breakdown bar, timeline).
- Shareable status-page view.
- README with architecture diagram, demo GIF, benchmarks, the security
  section (Section 6), and an honest "what I'd do next".
- Deploy frontend to Vercel, wire domain.

**Done when:** a stranger with the link can probe their own site and share
the result.

---

## 6. README requirement — the security section (do not skip)

When you write the README, add a short section titled:

> **"Security: why I don't just fetch whatever URL you give me."**

Walk through the SSRF threat model and your mitigations. Almost no student
project does threat modeling. A reviewer who sees this immediately reads you
as someone who thinks about production, not just features — and it directly
elevates the "hardened public endpoint" résumé bullet from a claim into
something you can defend in depth for fifteen minutes.

Concretely, that section should cover:

- **The threat:** a public endpoint that fetches arbitrary user-supplied URLs
  is a classic Server-Side Request Forgery (SSRF) vector. An attacker can ask
  your server to fetch internal addresses it can reach but they can't —
  cloud metadata endpoints (`169.254.169.254`), `localhost` services, private
  RFC 1918 ranges, link-local addresses.
- **DNS rebinding:** validating the hostname isn't enough — a hostname can
  resolve to a public IP at validation time and a private IP at fetch time.
  Mitigation: resolve once, validate the resolved IP, and connect to *that*
  IP (or re-validate the IP actually dialed).
- **Mitigations implemented:**
  - scheme allow-list (HTTP/HTTPS only),
  - block private / loopback / link-local / metadata IP ranges
    (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `127.0.0.0/8`,
    `169.254.0.0/16`, `::1`, `fc00::/7`),
  - DNS-rebinding defense (validate the resolved/dialed IP, not just the
    hostname),
  - strict per-request timeout,
  - response-size cap,
  - per-IP rate limiting.
- **Honest residual risk:** note what you did *not* fully solve and what
  you'd add next (e.g. egress firewall, redirect-following revalidation).
  Acknowledging residual risk reads as more credible than claiming it's
  airtight.

---

## 7. Ruthless cut list (if you fall behind)

Cut in this order. Never cut the last two.

1. Drop ICMP (needs raised privileges, fiddly on Fly) — keep HTTP/TCP/DNS.
2. Drop the 30-day history view — keep 24h.
3. Drop the Redis distributed lock — keep just rate limiting.
4. Drop the third region — two regions still tells the distributed story.

**Never cut:** the SSRF defense (Section 6) and the multi-region deployment.
Those two are the entire interview value of the project.

---

## 8. Résumé entry (matches existing style)

```
Pingr — Distributed Multi-Region Uptime Monitor          [Live: pingr.dev]
– Tech Stack: Go, WebSockets, PostgreSQL, Redis, Next.js, Fly.io, Docker
– Built a distributed monitoring platform with Go probe workers deployed
  across 3 continents (US, EU, Asia) on Fly.io, performing protocol-level
  HTTP/TCP/DNS health checks with full timing breakdowns (DNS, TLS, TTFB).
– Engineered a hardened public endpoint with SSRF defenses — private-range
  IP filtering, DNS-rebinding protection, scheme allow-listing, and response
  caps — enabling safe anonymous probing of arbitrary user-supplied URLs.
– Implemented a concurrent fan-out coordinator aggregating multi-region
  results with sub-second failure detection, streamed live to clients over
  WebSockets with per-region latency comparison.
– Designed Redis-backed per-IP rate limiting and distributed locking with
  PostgreSQL time-series storage powering 24h/7d/30d uptime and p50/p95/p99
  latency analytics.
```

---

## 9. Definition of done

- [ ] Anyone can probe their own URL with no signup.
- [ ] Probe genuinely runs from 2–3 real Fly.io regions.
- [ ] SSRF defenses block internal/metadata/private targets, tested.
- [ ] Live results stream over WebSocket.
- [ ] History view with uptime % and latency percentiles.
- [ ] Per-IP rate limiting active.
- [ ] README includes the architecture diagram and the security section.
- [ ] Demo GIF in README; live link works on a clean device.