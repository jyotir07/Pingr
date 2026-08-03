package coordinator

import (
	"context"
	"testing"
	"time"
)

func TestMemoryLimiterBurstAndRefill(t *testing.T) {
	m := NewMemoryLimiter(600, 3) // 10 tokens/s, burst 3
	key := "127.0.0.1"

	for i := 0; i < 3; i++ {
		if ok, err := m.Allow(context.Background(), key); err != nil || !ok {
			t.Fatalf("allow %d: ok=%v err=%v, want ok", i, ok, err)
		}
	}
	if ok, err := m.Allow(context.Background(), key); err != nil || ok {
		t.Fatalf("4th allow: ok=%v err=%v, want denied", ok, err)
	}

	// ~150ms at 10 tokens/s refills >= 1 token.
	time.Sleep(150 * time.Millisecond)
	if ok, _ := m.Allow(context.Background(), key); !ok {
		t.Fatal("allow after refill should pass")
	}
}

func TestMemoryLimiterKeysAreIndependent(t *testing.T) {
	m := NewMemoryLimiter(1, 1) // 1 token/min, burst 1
	if ok, _ := m.Allow(context.Background(), "a"); !ok {
		t.Fatal("first allow for a should pass")
	}
	if ok, _ := m.Allow(context.Background(), "a"); ok {
		t.Fatal("second allow for a should be denied")
	}
	if ok, _ := m.Allow(context.Background(), "b"); !ok {
		t.Fatal("allow for b should not be affected by a")
	}
}
