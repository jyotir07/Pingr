package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is loaded from environment variables for both binaries. In dev
// (PINGR_ENV=dev) it points at two local workers and no external stores.
type Config struct {
	Env          string
	Port         string
	Region       string
	Workers      []string
	ProbeTimeout time.Duration
}

func Load() Config {
	return Config{
		Env:          getenv("PINGR_ENV", "dev"),
		Port:         getenv("PINGR_PORT", "8080"),
		Region:       getenv("PINGR_REGION", "local"),
		Workers:      splitList(getenv("WORKER_HOSTS", "http://localhost:8081,http://localhost:8082")),
		ProbeTimeout: time.Duration(getenvInt("PINGR_PROBE_TIMEOUT_MS", 8000)) * time.Millisecond,
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
