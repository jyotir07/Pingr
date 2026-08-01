package probe

// Result is a structured outcome for a single probe. OK is true when the
// probe completed and (for HTTP) received a response; every failure is
// reported in Error rather than as a Go error, so callers can serialize a
// populated Result even for a down target.
type Result struct {
	Region string `json:"region,omitempty"`
	OK     bool   `json:"ok"`
	Status int    `json:"status,omitempty"`
	Timing Timing `json:"timing"`
	Error  string `json:"error,omitempty"`
}

// Timing holds the per-phase breakdown in milliseconds. It matches the wire
// protocol shared between workers, the coordinator, and the browser.
type Timing struct {
	DNSMs     int64 `json:"dnsMs,omitempty"`
	ConnectMs int64 `json:"connectMs,omitempty"`
	TLSMs     int64 `json:"tlsMs,omitempty"`
	TTFBMs    int64 `json:"ttfbMs,omitempty"`
	TotalMs   int64 `json:"totalMs,omitempty"`
}
