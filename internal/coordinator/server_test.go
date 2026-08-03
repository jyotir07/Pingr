package coordinator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jyotir07/pingr/internal/config"
	"github.com/jyotir07/pingr/internal/probe"
)

func fakeWorker(region string, sleep time.Duration) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sleep > 0 {
			time.Sleep(sleep)
		}
		res := probe.Result{
			Region: region,
			OK:     true,
			Status: 200,
			Timing: probe.Timing{TotalMs: 100},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	}))
}

func newTestServer(workers []string) *httptest.Server {
	cfg := config.Config{
		Env:                   "test",
		ProbeTimeout:          5 * time.Second,
		Workers:               workers,
		AllowedOrigins:        []string{"http://localhost:3000"},
		AllowedOriginPatterns: []string{"localhost", "http://localhost:3000"},
		LimitRPM:              600, // 10 tokens/s so tests never trip the bucket
		Burst:                 10,
	}
	s, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return httptest.NewServer(s.handler())
}

func TestProbeStreamsResultsOverWS(t *testing.T) {
	w1 := fakeWorker("iad", 50*time.Millisecond)
	defer w1.Close()
	w2 := fakeWorker("ams", 50*time.Millisecond)
	defer w2.Close()

	ts := newTestServer([]string{w1.URL, w2.URL})
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/probe", "application/json", strings.NewReader(`{"url":"https://example.com"}`))
	if err != nil {
		t.Fatalf("POST /api/probe: %v", err)
	}
	var acc probeAccepted
	if err := json.NewDecoder(resp.Body).Decode(&acc); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}
	resp.Body.Close()
	if acc.ID == "" {
		t.Fatal("expected a probe id")
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?id=" + acc.ID
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer c.CloseNow()

	var regions []string
	var done *Aggregate
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		var m wsMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("bad message: %v", err)
		}
		switch m.Type {
		case "region":
			regions = append(regions, m.Region)
		case "done":
			done = m.Aggregate
		default:
			t.Fatalf("unexpected message type %q", m.Type)
		}
		if done != nil {
			break
		}
	}

	if len(regions) != 2 {
		t.Fatalf("got %d region messages, want 2: %v", len(regions), regions)
	}
	if done.OKCount != 2 {
		t.Errorf("done okCount = %d, want 2", done.OKCount)
	}
	if done.Regions != 2 {
		t.Errorf("done regions = %d, want 2", done.Regions)
	}
}

func TestLateSubscriberGetsFullReplay(t *testing.T) {
	w := fakeWorker("iad", 30*time.Millisecond)
	defer w.Close()

	ts := newTestServer([]string{w.URL})
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/probe", "application/json", strings.NewReader(`{"url":"https://example.com"}`))
	if err != nil {
		t.Fatalf("POST /api/probe: %v", err)
	}
	var acc probeAccepted
	if err := json.NewDecoder(resp.Body).Decode(&acc); err != nil {
		t.Fatalf("decode accepted: %v", err)
	}
	resp.Body.Close()

	// Wait for the probe to finish before connecting, so everything arrives
	// via replay.
	time.Sleep(300 * time.Millisecond)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?id=" + acc.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer c.CloseNow()

	var regions []string
	var done *Aggregate
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		var m wsMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("bad message: %v", err)
		}
		if m.Type == "region" {
			regions = append(regions, m.Region)
		}
		if m.Type == "done" {
			done = m.Aggregate
		}
		if done != nil {
			break
		}
	}

	if len(regions) != 1 || done == nil {
		t.Fatalf("late subscriber got regions=%v done=%v, want one region + done", regions, done)
	}
}

func TestSingleConcurrentProbePerIP(t *testing.T) {
	w := fakeWorker("iad", 500*time.Millisecond)
	defer w.Close()

	ts := newTestServer([]string{w.URL})
	defer ts.Close()

	post := func() int {
		resp, err := http.Post(ts.URL+"/api/probe", "application/json", strings.NewReader(`{"url":"https://example.com"}`))
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// The first probe's worker sleeps 500ms, so the in-flight slot stays held
	// while the second request arrives.
	if code := post(); code != http.StatusOK {
		t.Fatalf("first probe status = %d, want 200", code)
	}
	if code := post(); code != http.StatusTooManyRequests {
		t.Fatalf("concurrent probe status = %d, want 429", code)
	}

	// Once the first probe drains, the IP is free again.
	time.Sleep(600 * time.Millisecond)
	if code := post(); code != http.StatusOK {
		t.Fatalf("probe after drain status = %d, want 200", code)
	}
}

func TestSSRFRejectedBeforeProbe(t *testing.T) {
	ts := newTestServer(nil)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/probe", "application/json", strings.NewReader(`{"url":"http://169.254.169.254/"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("ssrf probe status = %d, want 400", resp.StatusCode)
	}
	var e apiError
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if e.Error.Code != "ssrf_blocked" {
		t.Errorf("error code = %q, want ssrf_blocked", e.Error.Code)
	}
}

func TestHistoryEndpointReturnsPersistedChecks(t *testing.T) {
	w := fakeWorker("iad", 0)
	defer w.Close()

	ts := newTestServer([]string{w.URL})
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/probe", "application/json", strings.NewReader(`{"url":"https://example.com"}`))
	if err != nil {
		t.Fatalf("POST /api/probe: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("probe status = %d, want 200", resp.StatusCode)
	}

	// Persistence runs after the WS done message, so poll until it lands.
	deadline := time.Now().Add(3 * time.Second)
	var got History
	for time.Now().Before(deadline) {
		resp, err := http.Get(ts.URL + "/api/history?url=https://example.com&window=24h")
		if err != nil {
			t.Fatalf("GET /api/history: %v", err)
		}
		var h History
		decodeErr := json.NewDecoder(resp.Body).Decode(&h)
		resp.Body.Close()
		if decodeErr == nil && h.Checks > 0 {
			got = h
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if got.Checks == 0 {
		t.Fatal("history never showed the persisted check")
	}
	if got.URL != "https://example.com" || got.Window != "24h" {
		t.Errorf("history url/window = %q/%q, want https://example.com/24h", got.URL, got.Window)
	}
	if len(got.Regions) != 1 || got.Regions[0].Region != "iad" {
		t.Fatalf("regions = %+v, want a single iad rollup", got.Regions)
	}
	rs := got.Regions[0]
	if rs.Checks != 1 || rs.OK != 1 || rs.UptimePct != 100 {
		t.Errorf("iad rollup = %d/%d/%.2f, want 1/1/100", rs.Checks, rs.OK, rs.UptimePct)
	}
	if rs.P50Ms != 100 || rs.P95Ms != 100 || rs.P99Ms != 100 {
		t.Errorf("iad percentiles = %d/%d/%d, want 100/100/100", rs.P50Ms, rs.P95Ms, rs.P99Ms)
	}
}

func TestHistoryRejectsBadWindowAndSSRF(t *testing.T) {
	ts := newTestServer(nil)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/history?url=https://example.com&window=1y")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad window status = %d, want 400", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/api/history?url=http://169.254.169.254/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("ssrf history status = %d, want 400", resp.StatusCode)
	}

	resp, err = http.Get(ts.URL + "/api/history")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing url status = %d, want 400", resp.StatusCode)
	}
}
