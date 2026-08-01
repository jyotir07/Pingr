package ssrf

import (
	"context"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		{name: "https hostname", rawURL: "https://example.com/path?q=1"},
		{name: "http hostname", rawURL: "http://example.com"},
		{name: "public literal ip", rawURL: "https://8.8.8.8/"},
		{name: "public literal v6", rawURL: "http://[2001:4860:4860::8888]/"},

		{name: "blocked v4", rawURL: "http://169.254.169.254/", wantErr: true},
		{name: "loopback v4", rawURL: "http://127.0.0.1/", wantErr: true},
		{name: "loopback v6", rawURL: "http://[::1]/", wantErr: true},
		{name: "private range", rawURL: "http://10.0.0.5/", wantErr: true},
		{name: "metadata", rawURL: "https://169.254.169.254/latest/meta-data/", wantErr: true},

		{name: "bad scheme", rawURL: "ftp://example.com/", wantErr: true},
		{name: "file scheme", rawURL: "file:///etc/passwd", wantErr: true},
		{name: "no host", rawURL: "http://", wantErr: true},
		{name: "garbage", rawURL: "http://%zz", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Validate(tt.rawURL)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate(%q) error = %v, wantErr %v", tt.rawURL, err, tt.wantErr)
			}
		})
	}
}

func TestResolveAndCheck(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	u, err := Validate("http://localhost/")
	if err != nil {
		t.Fatalf("Validate(localhost) error: %v", err)
	}
	if _, err := ResolveAndCheck(ctx, u); err == nil {
		t.Error("ResolveAndCheck(localhost) = nil error, want blocked")
	}

	u, err = Validate("http://example.com/")
	if err != nil {
		t.Fatalf("Validate(example.com) error: %v", err)
	}
	if _, err := ResolveAndCheck(ctx, u); err != nil {
		t.Errorf("ResolveAndCheck(example.com) error: %v", err)
	}
}

func TestCheckRedirectTarget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := CheckRedirectTarget(ctx, "http://169.254.169.254/"); err == nil {
		t.Error("CheckRedirectTarget(metadata) = nil error, want blocked")
	}
	if err := CheckRedirectTarget(ctx, "https://example.com/"); err != nil {
		t.Errorf("CheckRedirectTarget(example.com) error: %v", err)
	}
}
