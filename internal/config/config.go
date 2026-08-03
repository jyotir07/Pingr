package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is loaded from environment variables for both binaries. In dev
// (PINGR_ENV=dev) it points at two local workers and no external stores.
type Config struct {
	Env                   string
	Port                  string
	Region                string
	Workers               []string
	ProbeTimeout          time.Duration
	AllowedOrigins        []string
	AllowedOriginPatterns []string
	DatabaseURL           string
	RedisURL              string
	LimitRPM              int
	Burst                 int
}

func Load() Config {
	origins := splitList(getenv("PINGR_ALLOWED_ORIGINS", "http://localhost:3000,https://pingr.dev"))
	return Config{
		Env:                  getenv("PINGR_ENV", "dev"),
		Port:                 getenv("PINGR_PORT", "8080"),
		Region:               getenv("FLY_REGION", getenv("PINGR_REGION", "local")),
		Workers:              splitList(getenv("WORKER_HOSTS", "http://localhost:8081,http://localhost:8082")),
		ProbeTimeout:         time.Duration(getenvInt("PINGR_PROBE_TIMEOUT_MS", 8000)) * time.Millisecond,
		AllowedOrigins:        origins,
		AllowedOriginPatterns: originPatterns(origins),
		DatabaseURL:           getenv("DATABASE_URL", ""),
		RedisURL:              getenv("REDIS_URL", ""),
		LimitRPM:              getenvInt("LIMIT_RPM", 10),
		Burst:                 getenvInt("BURST", 3),
	}
}

// originPatterns returns both the host and the full origin form of each
// allowed origin, matching how websocket.Accept's OriginPatterns are matched.
func originPatterns(origins []string) []string {
	var patterns []string
	for _, o := range origins {
		u, err := url.Parse(o)
		if err != nil {
			continue
		}
		patterns = append(patterns, u.Hostname(), o)
	}
	return patterns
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
