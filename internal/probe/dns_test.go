package probe

import (
	"context"
	"testing"
	"time"
)

func TestDNS(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantOK  bool
		wantErr bool
	}{
		{name: "resolves", host: "example.com", wantOK: true},
		{name: "nxdomain", host: "does-not-exist.invalid", wantOK: false},
		{name: "empty host", host: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			res, err := DNS(ctx, tt.host)
			if (err != nil) != tt.wantErr {
				t.Fatalf("DNS() error = %v, wantErr %v", err, tt.wantErr)
			}
			if res.OK != tt.wantOK {
				t.Fatalf("OK = %v, want %v (error: %q)", res.OK, tt.wantOK, res.Error)
			}
			if !tt.wantErr && res.Timing.DNSMs <= 0 {
				t.Errorf("DNSMs = %d, want > 0", res.Timing.DNSMs)
			}
		})
	}
}
