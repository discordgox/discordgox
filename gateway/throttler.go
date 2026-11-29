package gateway

import (
	"context"
	"sync"
	"time"
)

// IdentifyThrottler coordinates Gateway Opcode 2 (Identify) rate limits across shards
// respecting Discord's max_concurrency bucket rules.
type IdentifyThrottler interface {
	WaitForIdentify(ctx context.Context, shardID int) error
}

type identifyBucket struct {
	sem     chan struct{}
	resetAt time.Time
}

// MemoryIdentifyThrottler implements local max_concurrency bucketing (shardID % maxConcurrency)
// with a configurable cooldown window (5 seconds in production Discord Gateway).
type MemoryIdentifyThrottler struct {
	maxConcurrency int
	window         time.Duration

	mu      sync.Mutex
	buckets map[int]*identifyBucket
}

// NewMemoryIdentifyThrottler constructs an IdentifyThrottler for maxConcurrency buckets.
// If maxConcurrency <= 0 it defaults to 1; if window <= 0 it defaults to 5 seconds.
func NewMemoryIdentifyThrottler(maxConcurrency int, window time.Duration) *MemoryIdentifyThrottler {
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	if window <= 0 {
		window = 5 * time.Second
	}
	return &MemoryIdentifyThrottler{
		maxConcurrency: maxConcurrency,
		window:         window,
		buckets:        make(map[int]*identifyBucket, maxConcurrency),
	}
}

// WaitForIdentify blocks (cancellably via ctx) until shardID's concurrency bucket
// is permitted to send an IDENTIFY payload.
func (t *MemoryIdentifyThrottler) WaitForIdentify(ctx context.Context, shardID int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bucketID := shardID % t.maxConcurrency
	if bucketID < 0 {
		bucketID = -bucketID
	}

	t.mu.Lock()
	b, ok := t.buckets[bucketID]
	if !ok {
		b = &identifyBucket{sem: make(chan struct{}, 1)}
		t.buckets[bucketID] = b
	}
	t.mu.Unlock()

	select {
	case b.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-b.sem }()

	wait := time.Until(b.resetAt)
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	b.resetAt = time.Now().Add(t.window)
	return nil
}
