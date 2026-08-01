package ssrf

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDialContextBlocksPrivate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for _, addr := range []string{
		"127.0.0.1:80",
		"169.254.169.254:80",
		"10.0.0.5:80",
		"192.168.1.1:80",
		"[::1]:80",
		"localhost:1",
	} {
		conn, err := DialContext(ctx, "tcp", addr)
		if conn != nil {
			conn.Close()
			t.Errorf("DialContext(%s) dialed a blocked address", addr)
		}
		if err == nil {
			t.Errorf("DialContext(%s) = nil error, want blocked", addr)
		}
	}
}

func TestSafeHTTPClientBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hi"))
	}))
	defer srv.Close()

	client := SafeHTTPClient()
	resp, err := client.Get(srv.URL)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil {
		t.Fatal("SafeHTTPClient dialed loopback, want blocked")
	}
}
