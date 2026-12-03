package rest

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// RateLimitInfo describes a rate-limit wait or rejection event.
type RateLimitInfo struct {
	Method      string
	URL         string
	BucketRoute string
	MajorParam  string
	Hash        string
	Limit       int
	Remaining   int
	RetryAfter  time.Duration
	Global      bool
	Scope       string
}

// RateLimitError is returned when a request hits a rate limit and cannot retry or Wait is disabled.
type RateLimitError struct {
	Info RateLimitInfo
}

// Error returns a formatted rate-limit error string with scope, method, route, and retry-after duration.
func (e *RateLimitError) Error() string {
	kind := "route"
	if e.Info.Global {
		kind = "global"
	}
	return fmt.Sprintf("rest: %s rate limit hit on %s %s (retry after %s)", kind, e.Info.Method, e.Info.BucketRoute, e.Info.RetryAfter)
}

type hashEntry struct {
	hash       string
	lastAccess atomic.Int64 // UnixNano
}

type bucket struct {
	sem        chan struct{}
	mu         sync.Mutex
	key        string
	hash       string
	majorParam string
	limit      int
	remaining  int
	resetAt    time.Time
	lastAccess time.Time
	evicted    bool
}

type globalBucket struct {
	mu         sync.Mutex
	remaining  int
	resetAt    time.Time
	lastAccess time.Time
	evicted    bool
}

// SweepStats reports counts of idle rate-limiter entries evicted by SweepAll.
type SweepStats struct {
	Hashes        int
	Buckets       int
	GlobalBuckets int
}

const maxParsedRetryAfter = 24 * time.Hour

// RateLimiter tracks dynamic Discord X-RateLimit-Bucket hashes, per-bucket sequential
// queues with context cancellation, and the global per-second request budget.
type RateLimiter struct {
	mu            sync.RWMutex
	hashes        map[string]*hashEntry
	buckets       map[string]*bucket
	globalBuckets map[string]*globalBucket

	globalLimit       int
	offset            time.Duration
	maxRetryAfter     time.Duration
	rejectOnRateLimit bool
	onRateLimit       func(RateLimitInfo)
}

// NewRateLimiter constructs a RateLimiter with the given global request budget and reset offset.
func NewRateLimiter(globalRequestsPerSecond int, offset time.Duration) *RateLimiter {
	if globalRequestsPerSecond <= 0 {
		globalRequestsPerSecond = 50
	}
	if offset < 0 {
		offset = 0
	}
	return &RateLimiter{
		hashes:        make(map[string]*hashEntry),
		buckets:       make(map[string]*bucket),
		globalBuckets: make(map[string]*globalBucket),
		globalLimit:   globalRequestsPerSecond,
		offset:        offset,
	}
}

// Lease represents an acquired rate-limit slot that must be released after receiving the HTTP response.
type Lease struct {
	limiter       *RateLimiter
	bucket        *bucket
	route         Route
	authPartition string
	hashKey       string
	released      bool
	decremented   bool
}

// Acquire waits (cancellably via ctx) until both the route's sequential bucket
// and the global rate-limit budget allow sending the request.
func (r *RateLimiter) Acquire(ctx context.Context, route Route, authPartition, fullURL string) (*Lease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if authPartition == "" {
		authPartition = "default"
	}
	safeURL := redactURL(fullURL)

	if route.IsBurst {
		if err := r.waitAndConsumeGlobal(ctx, route, authPartition, safeURL); err != nil {
			return nil, err
		}
		return &Lease{
			limiter:       r,
			route:         route,
			authPartition: authPartition,
		}, nil
	}

	hashKey := authPartition + ":" + route.Method + ":" + route.BucketRoute
	for {
		hash := r.lookupOrDefaultHash(hashKey, route, authPartition)
		b := r.getOrCreateBucket(hash, route.MajorParam)

		select {
		case b.sem <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		b.mu.Lock()
		if b.evicted {
			b.mu.Unlock()
			<-b.sem
			continue
		}

		// Ensure semaphore release on any early return before returning the Lease.
		success := false
		defer func(target *bucket, okPtr *bool) {
			if !*okPtr {
				<-target.sem
			}
		}(b, &success)

		b.lastAccess = time.Now()
		now := b.lastAccess
		waitBucket := time.Duration(0)
		limit := b.limit
		remaining := b.remaining
		if remaining <= 0 && now.Before(b.resetAt) {
			waitBucket = b.resetAt.Sub(now)
		}
		b.mu.Unlock()

		if waitBucket > 0 {
			info := RateLimitInfo{
				Method:      route.Method,
				URL:         safeURL,
				BucketRoute: route.BucketRoute,
				MajorParam:  route.MajorParam,
				Hash:        hash,
				Limit:       limit,
				Remaining:   remaining,
				RetryAfter:  waitBucket,
				Scope:       "user",
			}
			if r.onRateLimit != nil {
				r.onRateLimit(info)
			}
			if r.rejectOnRateLimit || (r.maxRetryAfter > 0 && waitBucket > r.maxRetryAfter) {
				return nil, &RateLimitError{Info: info}
			}
			if err := sleepContext(ctx, waitBucket); err != nil {
				return nil, err
			}
		}

		if err := r.waitAndConsumeGlobal(ctx, route, authPartition, safeURL); err != nil {
			return nil, err
		}

		var decremented bool
		b.mu.Lock()
		if b.remaining > 0 {
			b.remaining--
			decremented = true
		}
		b.mu.Unlock()

		success = true
		return &Lease{
			limiter:       r,
			bucket:        b,
			route:         route,
			authPartition: authPartition,
			hashKey:       hashKey,
			decremented:   decremented,
		}, nil
	}
}

// Release updates bucket and global rate-limit state from response headers and releases the bucket slot.
func (l *Lease) Release(headers http.Header, statusCode int, retryAfterBody time.Duration, isGlobalBody bool) {
	if l == nil || l.released {
		return
	}
	l.released = true
	if l.bucket != nil {
		defer func() { <-l.bucket.sem }()
	}

	if headers == nil && retryAfterBody <= 0 {
		return
	}

	now := time.Now()
	var bucketHash, limitStr, remStr, resetAfterStr, retryStr, globalStr, scope string
	if headers != nil {
		bucketHash = headers.Get("X-RateLimit-Bucket")
		limitStr = headers.Get("X-RateLimit-Limit")
		remStr = headers.Get("X-RateLimit-Remaining")
		resetAfterStr = headers.Get("X-RateLimit-Reset-After")
		retryStr = headers.Get("Retry-After")
		globalStr = headers.Get("X-RateLimit-Global")
		scope = headers.Get("X-RateLimit-Scope")
	}

	var partitionedHash string
	if bucketHash != "" && l.hashKey != "" {
		partitionedHash = bucketHash
		if l.authPartition != "" && l.authPartition != "default" {
			partitionedHash = bucketHash + ":" + l.authPartition
		}
		l.limiter.updateHash(l.hashKey, partitionedHash, now)
	}

	isGlobal := isGlobalBody || globalStr != "" || scope == "global"
	if isGlobal {
		wait := retryAfterBody
		if wait <= 0 && retryStr != "" {
			wait = parseSecondsHeader(retryStr)
		}
		if wait > 0 {
			l.limiter.setGlobalReset(l.authPartition, now.Add(wait+l.limiter.offset))
		}
		return
	}

	if statusCode == http.StatusTooManyRequests && scope == "shared" {
		if l.decremented && l.bucket != nil {
			l.bucket.mu.Lock()
			l.bucket.remaining++
			if l.bucket.limit > 0 && l.bucket.remaining > l.bucket.limit {
				l.bucket.remaining = l.bucket.limit
			}
			l.bucket.mu.Unlock()
		}
		return
	}

	if l.bucket == nil {
		return
	}

	targets := []*bucket{l.bucket}
	if partitionedHash != "" && l.bucket.hash != partitionedHash {
		if learned := l.limiter.getOrCreateBucket(partitionedHash, l.route.MajorParam); learned != l.bucket {
			targets = append(targets, learned)
		}
	}

	var resetAfter time.Duration
	if resetAfterStr != "" {
		resetAfter = parseSecondsHeader(resetAfterStr)
	}
	if statusCode == http.StatusTooManyRequests {
		if retryAfterBody > resetAfter {
			resetAfter = retryAfterBody
		}
		if retryStr != "" {
			if hdrWait := parseSecondsHeader(retryStr); hdrWait > resetAfter {
				resetAfter = hdrWait
			}
		}
	}

	for _, b := range targets {
		b.mu.Lock()
		b.lastAccess = now
		if limitStr != "" {
			if v, err := strconv.Atoi(limitStr); err == nil {
				b.limit = v
			}
		}
		if remStr != "" {
			if v, err := strconv.Atoi(remStr); err == nil {
				b.remaining = v
			}
		}
		if statusCode == http.StatusTooManyRequests {
			b.remaining = 0
		}
		if resetAfter > 0 {
			b.resetAt = now.Add(resetAfter + l.limiter.offset)
		}
		b.mu.Unlock()
	}
}

func (r *RateLimiter) lookupOrDefaultHash(hashKey string, route Route, authPartition string) string {
	r.mu.RLock()
	entry, ok := r.hashes[hashKey]
	if ok {
		hash := entry.hash
		entry.lastAccess.Store(time.Now().UnixNano())
		r.mu.RUnlock()
		return hash
	}
	r.mu.RUnlock()
	return "default(" + authPartition + ":" + route.Method + ":" + route.BucketRoute + ")"
}

func (r *RateLimiter) updateHash(hashKey, hash string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, ok := r.hashes[hashKey]; ok {
		entry.hash = hash
		entry.lastAccess.Store(now.UnixNano())
		return
	}
	e := &hashEntry{hash: hash}
	e.lastAccess.Store(now.UnixNano())
	r.hashes[hashKey] = e
}

func (r *RateLimiter) getOrCreateBucket(hash, majorParam string) *bucket {
	key := hash + ":" + majorParam
	r.mu.RLock()
	b, ok := r.buckets[key]
	r.mu.RUnlock()
	if ok {
		return b
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok = r.buckets[key]; ok {
		return b
	}
	b = &bucket{
		sem:        make(chan struct{}, 1),
		key:        key,
		hash:       hash,
		majorParam: majorParam,
		remaining:  1,
		lastAccess: time.Now(),
	}
	r.buckets[key] = b
	return b
}

func (r *RateLimiter) getGlobalBucket(authPartition string) *globalBucket {
	if authPartition == "" {
		authPartition = "default"
	}
	r.mu.RLock()
	gb, ok := r.globalBuckets[authPartition]
	r.mu.RUnlock()
	if ok {
		return gb
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if gb, ok = r.globalBuckets[authPartition]; ok {
		return gb
	}
	gb = &globalBucket{
		remaining:  r.globalLimit,
		lastAccess: time.Now(),
	}
	r.globalBuckets[authPartition] = gb
	return gb
}

func (r *RateLimiter) setGlobalReset(authPartition string, resetAt time.Time) {
	for {
		gb := r.getGlobalBucket(authPartition)
		gb.mu.Lock()
		if gb.evicted {
			gb.mu.Unlock()
			continue
		}
		gb.lastAccess = time.Now()
		if resetAt.After(gb.resetAt) {
			gb.resetAt = resetAt
		}
		gb.remaining = 0
		gb.mu.Unlock()
		return
	}
}

func (r *RateLimiter) waitAndConsumeGlobal(ctx context.Context, route Route, authPartition, safeURL string) error {
	for {
		gb := r.getGlobalBucket(authPartition)
		gb.mu.Lock()
		if gb.evicted {
			gb.mu.Unlock()
			continue
		}
		now := time.Now()
		gb.lastAccess = now
		if gb.resetAt.IsZero() || !now.Before(gb.resetAt) {
			gb.resetAt = now.Add(time.Second)
			gb.remaining = r.globalLimit
		}
		if gb.remaining > 0 {
			gb.remaining--
			gb.mu.Unlock()
			return nil
		}
		wait := gb.resetAt.Sub(now)
		gb.mu.Unlock()

		info := RateLimitInfo{
			Method:      route.Method,
			URL:         safeURL,
			BucketRoute: route.BucketRoute,
			MajorParam:  route.MajorParam,
			Limit:       r.globalLimit,
			Remaining:   0,
			RetryAfter:  wait,
			Global:      true,
			Scope:       "global",
		}
		if r.onRateLimit != nil {
			r.onRateLimit(info)
		}
		if r.rejectOnRateLimit || (r.maxRetryAfter > 0 && wait > r.maxRetryAfter) {
			return &RateLimitError{Info: info}
		}
		if err := sleepContext(ctx, wait); err != nil {
			return err
		}
	}
}

// Sweep evicts idle cached route hashes, route buckets, and custom global buckets older than maxIdle.
func (r *RateLimiter) Sweep(maxIdle time.Duration) (sweptHashes, sweptBuckets int) {
	stats := r.SweepAll(maxIdle)
	return stats.Hashes, stats.Buckets
}

// SweepAll evicts idle cached route hashes, inactive route buckets, and inactive
// non-default global buckets older than maxIdle, returning per-category counts.
func (r *RateLimiter) SweepAll(maxIdle time.Duration) SweepStats {
	now := time.Now()
	cutoff := now.Add(-maxIdle)

	r.mu.Lock()
	defer r.mu.Unlock()

	var stats SweepStats
	for k, h := range r.hashes {
		if time.Unix(0, h.lastAccess.Load()).Before(cutoff) {
			delete(r.hashes, k)
			stats.Hashes++
		}
	}

	for k, b := range r.buckets {
		if len(b.sem) > 0 {
			continue
		}
		b.mu.Lock()
		idle := b.lastAccess.Before(cutoff) && now.After(b.resetAt)
		if idle {
			b.evicted = true
		}
		b.mu.Unlock()
		if idle {
			delete(r.buckets, k)
			stats.Buckets++
		}
	}

	for k, gb := range r.globalBuckets {
		if k == "default" || k == "anon" {
			continue
		}
		gb.mu.Lock()
		idle := gb.lastAccess.Before(cutoff) && now.After(gb.resetAt)
		if idle {
			gb.evicted = true
		}
		gb.mu.Unlock()
		if idle {
			delete(r.globalBuckets, k)
			stats.GlobalBuckets++
		}
	}
	return stats
}

func clampRetryAfter(secs float64) time.Duration {
	if math.IsNaN(secs) || math.IsInf(secs, 0) || secs <= 0 {
		return 0
	}
	if secs >= maxParsedRetryAfter.Seconds() {
		return maxParsedRetryAfter
	}
	return time.Duration(secs * float64(time.Second))
}

func parseSecondsHeader(raw string) time.Duration {
	secs, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return clampRetryAfter(secs)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
