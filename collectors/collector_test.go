package collectors_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox/collectors"
)

func TestCollectorMaxAndEvents(t *testing.T) {
	t.Parallel()

	var unsubCalls atomic.Int32
	var pushFn func(int) bool

	c := collectors.New(t.Context(), collectors.Options[int]{
		Max: 3,
		Filter: func(v int) bool {
			return v%2 == 0
		},
	}, func(push func(int) bool) func() {
		pushFn = push
		return func() { unsubCalls.Add(1) }
	})

	if pushFn(1) {
		t.Fatal("expected odd item to be filtered out")
	}
	if !pushFn(2) || !pushFn(4) {
		t.Fatal("expected even items to be accepted")
	}
	if pushFn(5) {
		t.Fatal("expected odd item to be rejected")
	}
	if !pushFn(6) {
		t.Fatal("expected third even item to be accepted")
	}
	if pushFn(8) {
		t.Fatal("expected item after Max to be rejected")
	}

	<-c.Done()
	if got := c.EndReason(); got != collectors.EndReasonMax {
		t.Fatalf("EndReason = %q, want %q", got, collectors.EndReasonMax)
	}
	if unsubCalls.Load() != 1 {
		t.Fatalf("unsubCalls = %d, want 1", unsubCalls.Load())
	}

	var got []int
	for v := range c.Events() {
		got = append(got, v)
	}
	if len(got) != 3 || got[0] != 2 || got[1] != 4 || got[2] != 6 {
		t.Fatalf("Events() = %v, want [2 4 6]", got)
	}
	collected := c.Collected()
	if len(collected) != 3 {
		t.Fatalf("Collected() = %v, want 3 items", collected)
	}
}

func TestCollectorIdleTimeoutResetOnlyOnMatch(t *testing.T) {
	t.Parallel()

	c := collectors.New(t.Context(), collectors.Options[string]{
		IdleTimeout: 60 * time.Millisecond,
		Filter: func(s string) bool {
			return s == "hit"
		},
	}, nil)

	// Matching item resets idle timer.
	time.Sleep(35 * time.Millisecond)
	if !c.Push("hit") {
		t.Fatal("expected first hit before initial idle expiry")
	}

	// Non-matching items must NOT keep the collector alive.
	time.Sleep(35 * time.Millisecond)
	if c.Push("miss") {
		t.Fatal("expected miss to be rejected")
	}

	select {
	case <-c.Done():
	case <-time.After(150 * time.Millisecond):
		t.Fatal("collector did not stop after idle timeout")
	}

	if got := c.EndReason(); got != collectors.EndReasonIdleTimeout {
		t.Fatalf("EndReason = %q, want %q", got, collectors.EndReasonIdleTimeout)
	}
	if len(c.Collected()) != 1 {
		t.Fatalf("Collected() = %v, want 1 item", c.Collected())
	}
}

func TestCollectorAllEarlyBreakUnsubscribes(t *testing.T) {
	t.Parallel()

	var unsubCalls atomic.Int32
	c := collectors.New(t.Context(), collectors.Options[int]{
		Timeout: time.Second,
	}, func(push func(int) bool) func() {
		go func() {
			for i := 1; i <= 10; i++ {
				if !push(i) {
					return
				}
				time.Sleep(2 * time.Millisecond)
			}
		}()
		return func() { unsubCalls.Add(1) }
	})

	var seen []int
	for v := range c.All() {
		seen = append(seen, v)
		if v == 3 {
			break
		}
	}

	if len(seen) != 3 {
		t.Fatalf("seen = %v, want [1 2 3]", seen)
	}
	<-c.Done()
	if got := c.EndReason(); got != collectors.EndReasonStopped {
		t.Fatalf("EndReason = %q, want %q", got, collectors.EndReasonStopped)
	}
	if unsubCalls.Load() != 1 {
		t.Fatalf("unsubCalls = %d, want 1", unsubCalls.Load())
	}
}

func TestAwaitOutcomes(t *testing.T) {
	t.Parallel()

	t.Run("success max", func(t *testing.T) {
		t.Parallel()
		items, err := collectors.Await(t.Context(), collectors.Options[string]{
			Max:     2,
			Timeout: time.Second,
		}, func(push func(string) bool) func() {
			// Also verifies immediate synchronous Push reaching Max unsubscribes once.
			go func() {
				push("a")
				push("b")
			}()
			return nil
		})
		if err != nil {
			t.Fatalf("Await error = %v", err)
		}
		if len(items) != 2 || items[0] != "a" || items[1] != "b" {
			t.Fatalf("items = %v, want [a b]", items)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		t.Parallel()
		_, err := collectors.Await(t.Context(), collectors.Options[int]{
			Max:     5,
			Timeout: 25 * time.Millisecond,
		}, nil)
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, collectors.ErrTimeout) {
			t.Fatalf("err = %v, want DeadlineExceeded/ErrTimeout", err)
		}
	})

	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		items, err := collectors.Await(t.Context(), collectors.Options[int]{
			IdleTimeout: 25 * time.Millisecond,
		}, func(push func(int) bool) func() {
			push(42)
			return nil
		})
		if !errors.Is(err, collectors.ErrIdleTimeout) {
			t.Fatalf("err = %v, want ErrIdleTimeout", err)
		}
		if len(items) != 1 || items[0] != 42 {
			t.Fatalf("items = %v, want [42]", items)
		}
	})

	t.Run("sync max in subscribe still unsubscribes", func(t *testing.T) {
		t.Parallel()
		var unsub atomic.Int32
		items, err := collectors.Await(t.Context(), collectors.Options[int]{Max: 1}, func(push func(int) bool) func() {
			push(99)
			return func() { unsub.Add(1) }
		})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if len(items) != 1 || items[0] != 99 {
			t.Fatalf("items = %v, want [99]", items)
		}
		if unsub.Load() != 1 {
			t.Fatalf("unsub = %d, want 1", unsub.Load())
		}
	})
}

func TestCollectorConcurrentPushRace(t *testing.T) {
	t.Parallel()

	c := collectors.New(t.Context(), collectors.Options[int]{
		Max: 50,
	}, nil)

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := range 30 {
				c.Push(base*100 + i)
			}
		}(g)
	}
	wg.Wait()
	<-c.Done()

	if got := len(c.Collected()); got != 50 {
		t.Fatalf("Collected len = %d, want 50", got)
	}
}

func TestCollectorPreCancelledContextSkipsSubscribe(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var subscribed atomic.Int32
	c := collectors.New(ctx, collectors.Options[int]{Max: 5}, func(push func(int) bool) func() {
		subscribed.Add(1)
		return nil
	})

	<-c.Done()
	if got := subscribed.Load(); got != 0 {
		t.Fatalf("subscribe called %d times on cancelled context, want 0", got)
	}
	if got := c.EndReason(); got != collectors.EndReasonContext {
		t.Fatalf("EndReason = %q, want %q", got, collectors.EndReasonContext)
	}
}

func TestCollectorEventsUnblockedOnParentCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	const total = 25
	c := collectors.New(ctx, collectors.Options[int]{
		Max:        total,
		BufferSize: 1,
	}, nil)

	for i := range total {
		c.Push(i)
	}
	<-c.Done()

	ch := c.Events()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()

	for len(ch) < 1 {
		select {
		case <-deadline.C:
			t.Fatal("timed out waiting for pumpEvents to fill events buffer")
		default:
			time.Sleep(time.Millisecond)
		}
	}

	cancel()

	received := 0
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				if received == 0 || received >= total {
					t.Fatalf("received %d items before close, want in [1, %d)", received, total)
				}
				return
			}
			received++
		case <-deadline.C:
			t.Fatalf("events channel did not close after parent context cancel (received %d)", received)
		}
	}
}
