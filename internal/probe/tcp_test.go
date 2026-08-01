package probe

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	port := ln.Addr().(*net.TCPAddr).Port

	tests := []struct {
		name    string
		host    string
		port    int
		wantOK  bool
		wantErr bool
	}{
		{name: "open port", host: "127.0.0.1", port: port, wantOK: true},
		{name: "refused", host: "127.0.0.1", port: 1, wantOK: false},
		{name: "empty host", host: "", port: 80, wantErr: true},
		{name: "bad port", host: "127.0.0.1", port: 70000, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			res, err := TCP(ctx, tt.host, tt.port)
			if (err != nil) != tt.wantErr {
				t.Fatalf("TCP() error = %v, wantErr %v", err, tt.wantErr)
			}
			if res.OK != tt.wantOK {
				t.Fatalf("OK = %v, want %v (error: %q)", res.OK, tt.wantOK, res.Error)
			}
			if tt.wantOK && res.Timing.ConnectMs < 0 {
				t.Errorf("ConnectMs = %d, want >= 0", res.Timing.ConnectMs)
			}
		})
	}
}
