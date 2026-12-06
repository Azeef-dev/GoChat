package ratelimit

import (
	"testing"
	"time"
)

func TestBucketBlocksAfterBurst(t *testing.T) {
	t0 := time.Now()
	b := NewBucket(1, 3, t0)

	for i := 0; i < 3; i++ {
		if !b.Allow(t0) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}

	if b.Allow(t0) {
		t.Fatal("4th request should be blocked")
	}
}

func TestBucketRefillsOverTime(t *testing.T) {
	t0 := time.Now()
	b := NewBucket(1, 3, t0)

	for i := 0; i < 3; i++ {
		b.Allow(t0)
	}

	if b.Allow(t0.Add(500 * time.Millisecond)) {
		t.Fatal("only half a token has refilled, request should be blocked")
	}

	if !b.Allow(t0.Add(1 * time.Second)) {
		t.Fatal("one full token has refilled, request should be allowed")
	}
}

func TestBucketRefillIsCappedAtBurst(t *testing.T) {
	t0 := time.Now()
	b := NewBucket(1, 3, t0)

	for i := 0; i < 3; i++ {
		b.Allow(t0)
	}

	later := t0.Add(time.Hour)
	allowed := 0
	for i := 0; i < 10; i++ {
		if b.Allow(later) {
			allowed++
		}
	}

	if allowed != 3 {
		t.Fatalf("allowed %d requests after a long pause, want 3", allowed)
	}
}

func TestLimiterTracksKeysSeparately(t *testing.T) {
	l := NewLimiter(1, 1)
	fixed := time.Now()
	l.now = func() time.Time { return fixed }

	if !l.Allow("1.1.1.1") {
		t.Fatal("first request from 1.1.1.1 should pass")
	}
	if l.Allow("1.1.1.1") {
		t.Fatal("second request from 1.1.1.1 should be blocked")
	}
	if !l.Allow("2.2.2.2") {
		t.Fatal("first request from 2.2.2.2 should pass")
	}
}

func TestLimiterCleanupRemovesIdleKeys(t *testing.T) {
	l := NewLimiter(1, 1)
	current := time.Now()
	l.now = func() time.Time { return current }

	l.Allow("a")
	l.Allow("b")

	current = current.Add(10 * time.Minute)

	if removed := l.Cleanup(5 * time.Minute); removed != 2 {
		t.Fatalf("removed %d keys, want 2", removed)
	}
	if l.Len() != 0 {
		t.Fatalf("limiter still tracks %d keys, want 0", l.Len())
	}
}