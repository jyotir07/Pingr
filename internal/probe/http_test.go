package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("hello"))
	}))
	defer srv.Close()

	tests := []struct {
		name       string
		url        string
		timeout    time.Duration
		wantErr    bool
		wantOK     bool
		wantStatus int
	}{
		{name: "ok", url: srv.URL, timeout: 5 * time.Second, wantOK: true, wantStatus: 200},
		{name: "not found", url: srv.URL + "/missing", timeout: 5 * time.Second, wantOK: true, wantStatus: 404},
		{name: "connection refused", url: "http://127.0.0.1:1/", timeout: 5 * time.Second, wantOK: false},
		{name: "timeout", url: "http://10.255.255.1/", timeout: 500 * time.Millisecond, wantOK: false},
		{name: "bad scheme", url: "ftp://example.com/", timeout: 5 * time.Second, wantErr: true},
		{name: "no host", url: "http://", timeout: 5 * time.Second, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), tt.timeout)
			defer cancel()

			res, err := HTTP(ctx, tt.url)
			if (err != nil) != tt.wantErr {
				t.Fatalf("HTTP() error = %v, wantErr %v", err, tt.wantErr)
			}
			if res.OK != tt.wantOK {
				t.Fatalf("OK = %v, want %v (error: %q)", res.OK, tt.wantOK, res.Error)
			}
			if tt.wantStatus != 0 && res.Status != tt.wantStatus {
				t.Errorf("Status = %d, want %d", res.Status, tt.wantStatus)
			}
			if tt.wantErr {
				return
			}
			if res.Timing.TotalMs <= 0 {
				t.Errorf("TotalMs = %d, want > 0", res.Timing.TotalMs)
			}
			if res.Timing.TTFBMs > res.Timing.TotalMs {
				t.Errorf("TTFBMs %d > TotalMs %d", res.Timing.TTFBMs, res.Timing.TotalMs)
			}
		})
	}
}

func TestHTTPTimingBreakdown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := HTTP(ctx, srv.URL)
	if err != nil {
		t.Fatalf("HTTP() error: %v", err)
	}
	if !res.OK {
		t.Fatalf("expected ok, got error: %s", res.Error)
	}
	if res.Timing.ConnectMs < 0 {
		t.Errorf("ConnectMs = %d, want >= 0", res.Timing.ConnectMs)
	}
	if res.Timing.TTFBMs <= 0 {
		t.Errorf("TTFBMs = %d, want > 0", res.Timing.TTFBMs)
	}
	if res.Timing.TLSMs != 0 {
		t.Errorf("TLSMs = %d, want 0 for plain http", res.Timing.TLSMs)
	}
}

func TestHTTPRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := HTTP(ctx, srv.URL+"/hop")
	if err != nil {
		t.Fatalf("HTTP() error: %v", err)
	}
	if !res.OK || res.Status != 200 {
		t.Fatalf("after redirect: OK = %v, Status = %d (error: %q)", res.OK, res.Status, res.Error)
	}
}

func TestHTTPResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("this body is over ten bytes"))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := HTTP(ctx, srv.URL, HTTPOptions{MaxResponseBytes: 10})
	if err != nil {
		t.Fatalf("HTTP() error: %v", err)
	}
	if res.OK {
		t.Fatal("expected probe to fail on oversized body")
	}
	if res.Error == "" {
		t.Fatal("expected an error message")
	}
}
