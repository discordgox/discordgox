// Package collectors provides generic, context-aware event collectors and
// awaiters (inspired by discord.js Collector, AwaitMessages, AwaitMessageComponent)
// built on Go concurrency primitives and iter.Seq.
package collectors

import (
	"context"
	"errors"
	"iter"
	"sync"
	"time"
)

// EndReason describes why a Collector stopped collecting events.
type EndReason string

const (
	// EndReasonMax indicates the collector reached Options.Max accepted items.
	EndReasonMax EndReason = "max"
	// EndReasonTimeout indicates Options.Timeout elapsed.
	EndReasonTimeout EndReason = "timeout"
	// EndReasonIdleTimeout indicates Options.IdleTimeout elapsed without a matching item.
	EndReasonIdleTimeout EndReason = "idle"
	// EndReasonContext indicates the parent context was canceled or expired.
	EndReasonContext EndReason = "context"
	// EndReasonStopped indicates Stop was called explicitly (or All broke early).
	EndReasonStopped EndReason = "stopped"
)

var (
	// ErrTimeout indicates the collector stopped because Options.Timeout elapsed.
	// It aliases context.DeadlineExceeded so errors.Is matches both.
	ErrTimeout = context.DeadlineExceeded
	// ErrIdleTimeout indicates the collector stopped because Options.IdleTimeout elapsed.
	ErrIdleTimeout = errors.New("collectors: idle timeout exceeded")
	// ErrStopped indicates the collector was explicitly stopped before completing.
	ErrStopped = errors.New("collectors: stopped")
)

// SubscribeFunc registers a push callback with an event source and returns an
// unsubscribe callback invoked once when the collector finishes.
type SubscribeFunc[T any] func(push func(T) bool) (unsubscribe func())

// Options configures a Collector or Await call.
type Options[T any] struct {
	// Filter selectively accepts items. Returning false ignores the item and does
	// NOT reset IdleTimeout or count toward Max. Nil accepts all items.
	Filter func(T) bool
	// Max stops the collector once this many matching items are collected.
	// Zero or negative means unlimited.
	Max int
	// Timeout is the maximum total lifetime of the collector.
	Timeout time.Duration
	// IdleTimeout stops the collector if no matching item arrives within this duration.
	IdleTimeout time.Duration
	// BufferSize configures the channel capacity for Events(). Defaults to 64.
	BufferSize int
}

// Collector gathers filtered events from an arbitrary source until stopped,
// canceled, timed out, or Max items are collected.
type Collector[T any] struct {
	ctx  context.Context
	opts Options[T]

	mu          sync.Mutex
	collected   []T
	readCursor  int
	stopped     bool
	endReason   EndReason
	unsub       func()
	notifyCh    chan struct{}
	resetIdleCh chan struct{}
	doneCh      chan struct{}
	abortCh     chan struct{}
	doneOnce    sync.Once
	abortOnce   sync.Once

	eventsOnce sync.Once
	eventsCh   chan T
}

// New creates and starts a new Collector. If subscribe is non-nil, it is invoked
// to connect the collector's Push method to an event stream, and the returned
// unsubscribe function is called automatically when collection finishes.
func New[T any](ctx context.Context, opts Options[T], subscribe SubscribeFunc[T]) *Collector[T] {
	if ctx == nil {
		ctx = context.Background()
	}

	c := &Collector[T]{
		ctx:         ctx,
		opts:        opts,
		notifyCh:    newNotifyCh(),
		resetIdleCh: make(chan struct{}, 1),
		doneCh:      make(chan struct{}),
		abortCh:     make(chan struct{}),
	}

	if ctx.Err() != nil {
		c.finish(EndReasonContext, true)
		return c
	}

	if subscribe != nil {
		unsub := subscribe(c.Push)
		if unsub != nil {
			c.mu.Lock()
			alreadyStopped := c.stopped
			if !alreadyStopped {
				c.unsub = unsub
			}
			c.mu.Unlock()
			if alreadyStopped {
				unsub()
			}
		}
	}

	if ctx.Done() != nil || opts.Timeout > 0 || opts.IdleTimeout > 0 {
		go c.monitorTimers()
	}

	return c
}

func newNotifyCh() chan struct{} {
	return make(chan struct{})
}

// Push submits an item to the collector. It returns true if the item passed the
// filter and was collected, or false if ignored or the collector already stopped.
func (c *Collector[T]) Push(item T) bool {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return false
	}
	c.mu.Unlock()

	if c.opts.Filter != nil && !c.opts.Filter(item) {
		return false
	}

	var unsub func()
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return false
	}
	if c.opts.Max > 0 && len(c.collected) >= c.opts.Max {
		c.mu.Unlock()
		return false
	}

	c.collected = append(c.collected, item)
	reachedMax := c.opts.Max > 0 && len(c.collected) >= c.opts.Max
	if reachedMax {
		c.stopped = true
		c.endReason = EndReasonMax
		unsub = c.unsub
		c.unsub = nil
	}
	c.signalNotifyLocked()
	c.mu.Unlock()

	if !reachedMax && c.opts.IdleTimeout > 0 {
		select {
		case c.resetIdleCh <- struct{}{}:
		default:
		}
	}
	if reachedMax {
		c.doneOnce.Do(func() { close(c.doneCh) })
		if unsub != nil {
			unsub()
		}
	}
	return true
}

func (c *Collector[T]) signalNotifyLocked() {
	close(c.notifyCh)
	c.notifyCh = newNotifyCh()
}

func (c *Collector[T]) finish(reason EndReason, abortEvents bool) {
	c.mu.Lock()
	if !c.stopped {
		c.stopped = true
		c.endReason = reason
	}
	unsub := c.unsub
	c.unsub = nil
	c.signalNotifyLocked()
	c.mu.Unlock()

	c.doneOnce.Do(func() { close(c.doneCh) })
	if abortEvents {
		c.abortOnce.Do(func() { close(c.abortCh) })
	}
	if unsub != nil {
		unsub()
	}
}

// Stop terminates the collector with reason (defaulting to EndReasonStopped if empty).
// Any active Events stream aborts immediately when Stop is called.
func (c *Collector[T]) Stop(reason ...EndReason) {
	r := EndReasonStopped
	if len(reason) > 0 && reason[0] != "" {
		r = reason[0]
	}
	c.finish(r, true)
}

// Done returns a channel closed once the collector stops accepting new items.
func (c *Collector[T]) Done() <-chan struct{} {
	return c.doneCh
}

// EndReason returns why the collector stopped, or "" if still active.
func (c *Collector[T]) EndReason() EndReason {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.endReason
}

// Collected returns a shallow snapshot of all matching items collected so far.
func (c *Collector[T]) Collected() []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.collected) == 0 {
		return nil
	}
	out := make([]T, len(c.collected))
	copy(out, c.collected)
	return out
}

// Next waits for and returns the next unconsumed collected item, advancing the
// shared read cursor. Returns false if the collector ends with no unread items
// or ctx is canceled.
func (c *Collector[T]) Next(ctx context.Context) (T, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		c.mu.Lock()
		if c.readCursor < len(c.collected) {
			item := c.collected[c.readCursor]
			c.readCursor++
			c.mu.Unlock()
			return item, true
		}
		stopped := c.stopped
		ch := c.notifyCh
		c.mu.Unlock()

		if stopped {
			var zero T
			return zero, false
		}

		select {
		case <-ch:
		case <-c.doneCh:
		case <-ctx.Done():
			var zero T
			return zero, false
		}
	}
}

// Events returns a channel delivering unconsumed collected items in order and
// closing once all accepted items have been delivered after the collector stops
// (or immediately if Stop is called / parent context is canceled).
func (c *Collector[T]) Events() <-chan T {
	c.eventsOnce.Do(func() {
		buf := c.opts.BufferSize
		if buf <= 0 {
			buf = 64
		}
		c.eventsCh = make(chan T, buf)
		go c.pumpEvents()
	})
	return c.eventsCh
}

func (c *Collector[T]) pumpEvents() {
	defer close(c.eventsCh)
	for {
		c.mu.Lock()
		if c.readCursor < len(c.collected) {
			item := c.collected[c.readCursor]
			c.readCursor++
			c.mu.Unlock()
			select {
			case c.eventsCh <- item:
				continue
			case <-c.abortCh:
				return
			case <-c.ctx.Done():
				return
			}
		}
		stopped := c.stopped
		ch := c.notifyCh
		c.mu.Unlock()

		if stopped {
			return
		}

		select {
		case <-ch:
		case <-c.doneCh:
		case <-c.abortCh:
			return
		case <-c.ctx.Done():
			return
		}
	}
}

// All returns an iter.Seq[T] yielding unconsumed items until the collector ends
// and drains all accepted items, or until the loop breaks early. Breaking early
// stops the collector with EndReasonStopped if it is still running.
func (c *Collector[T]) All() iter.Seq[T] {
	return func(yield func(T) bool) {
		for {
			item, ok := c.Next(c.ctx)
			if !ok {
				return
			}
			if !yield(item) {
				c.Stop(EndReasonStopped)
				return
			}
		}
	}
}

func (c *Collector[T]) monitorTimers() {
	var (
		totalTimer *time.Timer
		totalCh    <-chan time.Time
		idleTimer  *time.Timer
		idleCh     <-chan time.Time
	)

	if c.opts.Timeout > 0 {
		totalTimer = time.NewTimer(c.opts.Timeout)
		defer totalTimer.Stop()
		totalCh = totalTimer.C
	}
	if c.opts.IdleTimeout > 0 {
		idleTimer = time.NewTimer(c.opts.IdleTimeout)
		defer idleTimer.Stop()
		idleCh = idleTimer.C
	}

	for {
		select {
		case <-c.doneCh:
			return
		case <-c.ctx.Done():
			c.finish(EndReasonContext, true)
			return
		case <-totalCh:
			c.finish(EndReasonTimeout, false)
			return
		case <-idleCh:
			c.finish(EndReasonIdleTimeout, false)
			return
		case <-c.resetIdleCh:
			if idleTimer != nil {
				idleTimer.Reset(c.opts.IdleTimeout)
			}
		}
	}
}

// Await collects items using opts until completion and returns the collected slice.
// It returns nil error only when stopping via EndReasonMax (or if no timeout/stop
// error applies), otherwise returning an error matching the EndReason.
func Await[T any](ctx context.Context, opts Options[T], subscribe SubscribeFunc[T]) ([]T, error) {
	c := New(ctx, opts, subscribe)
	<-c.Done()

	items := c.Collected()
	switch c.EndReason() {
	case EndReasonMax:
		return items, nil
	case EndReasonTimeout:
		return items, ErrTimeout
	case EndReasonIdleTimeout:
		return items, ErrIdleTimeout
	case EndReasonStopped:
		return items, ErrStopped
	case EndReasonContext:
		if ctx != nil && ctx.Err() != nil {
			return items, ctx.Err()
		}
		return items, context.Canceled
	default:
		return items, nil
	}
}
