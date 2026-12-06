package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Bucket is a token bucket. It is NOT safe for concurrent use,
// so use it from a single goroutine or wrap it in a Limiter.
type Bucket struct {
	tokens float64
	rate   float64
	burst  float64
	last   time.Time
}

// NewBucket creates a full bucket. rate is tokens per second, burst is the maximum size.
func NewBucket(rate float64, burst int, now time.Time) *Bucket {
	return &Bucket{
		tokens: float64(burst),
		rate:   rate,
		burst:  float64(burst),
		last:   now,
	}
}

// Allow takes one token if available.
func (b *Bucket) Allow(now time.Time) bool {
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
	}
	b.last = now

	if b.tokens < 1 {
		return false
	}

	b.tokens--
	return true
}

// Limiter keeps one Bucket per key (for example one per IP address).
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*Bucket
	rate    float64
	burst   int
	now     func() time.Time
}

// NewLimiter creates a limiter that allows rate requests per second with the given burst.
func NewLimiter(rate float64, burst int) *Limiter {
	return &Limiter{
		buckets: make(map[string]*Bucket),
		rate:    rate,
		burst:   burst,
		now:     time.Now,
	}
}

// Allow reports whether the key may perform one more action right now.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()

	b, ok := l.buckets[key]
	if !ok {
		b = NewBucket(l.rate, l.burst, now)
		l.buckets[key] = b
	}

	return b.Allow(now)
}

// Len returns how many keys are currently tracked.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return len(l.buckets)
}

// Cleanup removes keys that were idle for longer than maxIdle and returns how many were removed.
func (l *Limiter) Cleanup(maxIdle time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	removed := 0

	for key, b := range l.buckets {
		if now.Sub(b.last) > maxIdle {
			delete(l.buckets, key)
			removed++
		}
	}

	return removed
}

// RunCleanup calls Cleanup periodically until ctx is cancelled.
func (l *Limiter) RunCleanup(ctx context.Context, every, maxIdle time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.Cleanup(maxIdle)
		}
	}
}