package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jyotir07/pingr/internal/config"
	"github.com/jyotir07/pingr/internal/probe"
	"github.com/jyotir07/pingr/internal/ssrf"
)

const (
	streamRetention  = 5 * time.Minute
	overallTimeout   = 15 * time.Second
	wsSessionTimeout = 60 * time.Second
	wsReadLimit      = 4096
)

// Server is the public entry point: it validates URLs, fans out to workers,
// streams per-region results over WebSockets, and (in later phases) persists
// them.
type Server struct {
	cfg     config.Config
	workers []string
	streams *registry

	inflight sync.Map // client IP -> struct{}; one probe in flight per IP

	allowedOrigins       map[string]struct{}
	allowedOriginPatterns []string
}

func New(cfg config.Config) *Server {
	origins := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		origins[normalizeOrigin(o)] = struct{}{}
	}
	return &Server{
		cfg:                   cfg,
		workers:               cfg.Workers,
		streams:               newRegistry(streamRetention),
		allowedOrigins:        origins,
		allowedOriginPatterns: cfg.AllowedOriginPatterns,
	}
}

func (s *Server) ListenAndServe() error {
	srv := &http.Server{
		Addr:              ":" + s.cfg.Port,
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return srv.ListenAndServe()
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/api/probe", s.handleProbe)
	mux.HandleFunc("/ws", s.handleWS)
	return s.cors(mux)
}

type probeRequestBody struct {
	URL string `json:"url"`
}

type probeAccepted struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "invalid_url", "method not allowed")
		return
	}

	var req probeRequestBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", "invalid request body")
		return
	}
	if req.URL == "" {
		writeError(w, http.StatusBadRequest, "invalid_url", "missing url")
		return
	}

	u, err := ssrf.Validate(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "ssrf_blocked", err.Error())
		return
	}
	validateCtx, cancelValidate := context.WithTimeout(r.Context(), overallTimeout)
	_, err = ssrf.ResolveAndCheck(validateCtx, u)
	cancelValidate()
	if err != nil {
		writeError(w, http.StatusBadRequest, "ssrf_blocked", err.Error())
		return
	}

	ip := clientIP(r)
	if _, loaded := s.inflight.LoadOrStore(ip, struct{}{}); loaded {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "a probe is already in flight from this IP")
		return
	}

	id := newID()
	// The probe runs in the background with its own context: r.Context() is
	// canceled as soon as this handler returns.
	probeCtx, cancel := context.WithTimeout(context.Background(), overallTimeout)
	go func() {
		defer cancel()
		defer s.inflight.Delete(ip)
		s.runProbe(probeCtx, id, u.String())
	}()

	writeJSON(w, http.StatusOK, probeAccepted{ID: id, URL: req.URL})
}

func (s *Server) runProbe(ctx context.Context, id, target string) {
	st := s.streams.create(id, target)

	_, agg := fanout(ctx, s.workers, target, s.cfg.ProbeTimeout, func(r probe.Result) {
		st.publish(wsMessage{Type: "region", Region: r.Region, Result: &r})
	})
	st.finish(agg)

	log.Printf("probe %s %s done: %d/%d regions ok, p95=%dms", id, target, agg.OKCount, agg.Regions, agg.P95Ms)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_url", "missing id")
		return
	}
	st, ok := s.streams.get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown_probe", "no such probe")
		return
	}

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: s.allowedOriginPatterns})
	if err != nil {
		log.Printf("ws accept: %v", err)
		return
	}
	defer c.CloseNow()

	c.SetReadLimit(wsReadLimit)

	// Write-only connection: CloseRead detects client disconnect and keeps
	// responding to control frames, so Ping and Close still work.
	wsCtx, cancel := context.WithTimeout(context.Background(), wsSessionTimeout)
	defer cancel()
	wsCtx = c.CloseRead(wsCtx)

	ch, replay := st.subscribe()
	defer st.unsubscribe(ch)

	// Keepalive ping every 15s to detect dead connections and keep the
	// connection alive through idle-timeout proxies.
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				pctx, pcancel := context.WithTimeout(wsCtx, 5*time.Second)
				err := c.Ping(pctx)
				pcancel()
				if err != nil {
					return
				}
			case <-wsCtx.Done():
				return
			}
		}
	}()

	for _, msg := range replay {
		if err := c.Write(wsCtx, websocket.MessageText, msg); err != nil {
			return
		}
	}
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				c.Close(websocket.StatusNormalClosure, "")
				return
			}
			if err := c.Write(wsCtx, websocket.MessageText, msg); err != nil {
				return
			}
		case <-wsCtx.Done():
			return
		}
	}
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			if _, ok := s.allowedOrigins[normalizeOrigin(origin)]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func normalizeOrigin(origin string) string {
	o := strings.TrimSuffix(strings.ToLower(origin), "/")
	if i := strings.Index(o, "://"); i >= 0 {
		return o
	}
	return "https://" + o
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	e := apiError{}
	e.Error.Code = code
	e.Error.Message = message
	writeJSON(w, status, e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
