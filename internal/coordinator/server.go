package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jyotir07/pingr/internal/config"
	"github.com/jyotir07/pingr/internal/probe"
	"github.com/jyotir07/pingr/internal/ssrf"
)

// Server is the public entry point: it validates URLs, fans out to workers,
// and (in later phases) streams results over WebSockets and persists them.
type Server struct {
	cfg     config.Config
	workers []string
}

func New(cfg config.Config) *Server {
	return &Server{cfg: cfg, workers: cfg.Workers}
}

func (s *Server) ListenAndServe() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/api/probe", s.handleProbe)

	srv := &http.Server{
		Addr:              ":" + s.cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return srv.ListenAndServe()
}

type probeRequestBody struct {
	URL string `json:"url"`
}

type probeResponse struct {
	ID        string         `json:"id"`
	URL       string         `json:"url"`
	Results   []probe.Result `json:"results"`
	Aggregate Aggregate      `json:"aggregate"`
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

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	u, err := ssrf.Validate(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "ssrf_blocked", err.Error())
		return
	}
	if _, err := ssrf.ResolveAndCheck(ctx, u); err != nil {
		writeError(w, http.StatusBadRequest, "ssrf_blocked", err.Error())
		return
	}

	results, agg := fanout(ctx, s.workers, u.String(), s.cfg.ProbeTimeout)

	writeJSON(w, http.StatusOK, probeResponse{
		ID:        newID(),
		URL:       req.URL,
		Results:   results,
		Aggregate: agg,
	})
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
