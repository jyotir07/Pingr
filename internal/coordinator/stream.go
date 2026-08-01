package coordinator

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/jyotir07/pingr/internal/probe"
)

// wsMessage is the wire shape sent over the /ws?id=... stream.
type wsMessage struct {
	Type      string        `json:"type"`
	Region    string        `json:"region,omitempty"`
	Result    *probe.Result `json:"result,omitempty"`
	Aggregate *Aggregate    `json:"aggregate,omitempty"`
	Code      string        `json:"code,omitempty"`
	Message   string        `json:"message,omitempty"`
}

// stream holds the state for one probe: the messages it produced and the
// WebSocket subscribers watching it. Messages are buffered so a client that
// connects after the probe finished still receives the full stream.
type stream struct {
	id  string
	url string

	mu       sync.Mutex
	messages []json.RawMessage
	done     bool
	subs     map[chan json.RawMessage]struct{}
}

// publish appends the message to the buffer and pushes it to every
// subscriber. A slow subscriber is dropped rather than blocking the probe.
func (s *stream) publish(m wsMessage) {
	data, err := json.Marshal(m)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, data)
	for ch := range s.subs {
		select {
		case ch <- data:
		default:
		}
	}
}

// finish publishes the aggregate "done" message and closes every subscriber
// channel so handlers can exit once the stream is drained.
func (s *stream) finish(agg Aggregate) {
	s.publish(wsMessage{Type: "done", Aggregate: &agg})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	for ch := range s.subs {
		close(ch)
	}
}

// subscribe registers a new subscriber channel. It returns the channel plus
// a copy of the messages published so far, which the caller replays before
// draining the channel. Messages published after subscribe arrive only on
// the channel, so nothing is duplicated or lost.
func (s *stream) subscribe() (chan json.RawMessage, []json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan json.RawMessage, 16)
	s.subs[ch] = struct{}{}
	if s.done {
		close(ch)
	}
	replay := make([]json.RawMessage, len(s.messages))
	copy(replay, s.messages)
	return ch, replay
}

func (s *stream) unsubscribe(ch chan json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.subs[ch]; ok {
		delete(s.subs, ch)
	}
}

// registry tracks in-flight and recently finished probes by id so WebSocket
// clients can attach late. Probes are dropped after retention to bound memory.
type registry struct {
	mu        sync.Mutex
	probes    map[string]*stream
	retention time.Duration
}

func newRegistry(retention time.Duration) *registry {
	return &registry{
		probes:    make(map[string]*stream),
		retention: retention,
	}
}

func (r *registry) create(id, url string) *stream {
	s := &stream{id: id, url: url, subs: make(map[chan json.RawMessage]struct{})}
	r.mu.Lock()
	r.probes[id] = s
	r.mu.Unlock()

	time.AfterFunc(r.retention, func() { r.delete(id) })
	return s
}

func (r *registry) get(id string) (*stream, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.probes[id]
	return s, ok
}

func (r *registry) delete(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.probes, id)
}
