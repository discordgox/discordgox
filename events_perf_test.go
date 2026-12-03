package discord

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/types"
)

func TestOnceHandlerFiresExactlyOnceConcurrently(t *testing.T) {
	c, err := New("", WithSyncEvents(true))
	if err != nil {
		t.Fatal(err)
	}

	ev := &MessageCreateEvent{ShardID: 0}
	for range 20 {
		var fired atomic.Int32
		Once(c, func(*MessageCreateEvent) {
			fired.Add(1)
		})

		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				emit(c, ev)
			}()
		}
		close(start)
		wg.Wait()

		if got := fired.Load(); got != 1 {
			t.Fatalf("Once handler fired %d times concurrently, want 1", got)
		}
	}
}

func TestUnsubscribeDuringConcurrentEmitRaceFree(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}

	ev := &MessageCreateEvent{ShardID: 0}
	var wg sync.WaitGroup
	var handled atomic.Int64

	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				emit(c, ev)
			}
		}()
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				var unsub func()
				if i%2 == 0 {
					unsub = On(c, func(*MessageCreateEvent) {
						handled.Add(1)
					})
				} else {
					unsub = Once(c, func(*MessageCreateEvent) {
						handled.Add(1)
					})
				}
				unsub()
			}
		}()
	}
	wg.Wait()
}

type captureEventWarnHandler struct {
	mu    sync.Mutex
	warns int
}

func (h *captureEventWarnHandler) Enabled(_ context.Context, lvl slog.Level) bool {
	return lvl >= slog.LevelWarn
}
func (h *captureEventWarnHandler) Handle(_ context.Context, _ slog.Record) error {
	h.mu.Lock()
	h.warns++
	h.mu.Unlock()
	return nil
}
func (h *captureEventWarnHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureEventWarnHandler) WithGroup(string) slog.Handler      { return h }

func TestMaxEventConcurrencyBoundsActiveHandlers(t *testing.T) {
	// Default policy with WithMaxEventConcurrency applies backpressure and bounds concurrency.
	c, err := New("", WithMaxEventConcurrency(4))
	if err != nil {
		t.Fatal(err)
	}

	var active atomic.Int32
	var maxSeen atomic.Int32
	var doneCount atomic.Int32
	allDone := make(chan struct{})

	On(c, func(*MessageCreateEvent) {
		cur := active.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		active.Add(-1)
		if doneCount.Add(1) == 20 {
			close(allDone)
		}
	})

	for range 20 {
		emit(c, &MessageCreateEvent{ShardID: 0})
	}
	select {
	case <-allDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for bounded handlers: done=%d/20", doneCount.Load())
	}
	if maxSeen.Load() > 4 {
		t.Fatalf("max concurrent handlers = %d, want <= 4", maxSeen.Load())
	}

	// OrderedOverflowDrop drops excess non-blocking dispatches with a warning log.
	warnHandler := &captureEventWarnHandler{}
	cDrop, err := New("",
		WithMaxEventConcurrency(2),
		WithOrderedChannelOverflow(OrderedOverflowDrop),
		WithLogger(slog.New(warnHandler)),
	)
	if err != nil {
		t.Fatal(err)
	}

	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	var ran atomic.Int32
	On(cDrop, func(*MessageCreateEvent) {
		started <- struct{}{}
		<-gate
		ran.Add(1)
	})

	for range 2 {
		emit(cDrop, &MessageCreateEvent{ShardID: 0})
	}
	<-started
	<-started

	// These 4 should be dropped immediately rather than blocking emit.
	for range 4 {
		emit(cDrop, &MessageCreateEvent{ShardID: 0})
	}
	close(gate)

	deadline := time.Now().Add(2 * time.Second)
	for ran.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	warnHandler.mu.Lock()
	warns := warnHandler.warns
	warnHandler.mu.Unlock()
	if ran.Load() != 2 || warns != 4 {
		t.Fatalf("drop policy ran=%d warns=%d, want ran=2 warns=4", ran.Load(), warns)
	}
}

func TestRawDispatchSkippedWithoutListenerAndClonedWithListener(t *testing.T) {
	c, err := New("", WithSyncEvents(true))
	if err != nil {
		t.Fatal(err)
	}

	if hasListeners[*RawDispatchEvent](c) {
		t.Fatal("expected hasListeners[*RawDispatchEvent] false initially")
	}

	payload := []byte(`{"id":"101","channel_id":"202","guild_id":"303","author":{"id":"404","username":"alice","discriminator":"0"},"content":"hello","timestamp":"2026-01-01T00:00:00Z","type":0}`)
	c.HandleRawDispatch(context.Background(), 0, "MESSAGE_CREATE", jsontext.Value(payload))

	if _, ok, _ := c.State.Messages.Get(context.Background(), cache.CompositeKey{ScopeID: 202, EntityID: 101}); !ok {
		t.Fatal("expected single-decode MESSAGE_CREATE to populate StateCache")
	}

	var gotRaw []byte
	unsub := c.OnRawDispatch(func(e *RawDispatchEvent) {
		gotRaw = e.Data
	})
	if !hasListeners[*RawDispatchEvent](c) {
		t.Fatal("expected hasListeners[*RawDispatchEvent] true after OnRawDispatch")
	}

	rawCopy := append([]byte(nil), payload...)
	c.HandleRawDispatch(context.Background(), 0, "MESSAGE_CREATE", jsontext.Value(rawCopy))
	copy(rawCopy, bytes.Repeat([]byte("X"), len(rawCopy)))

	if !bytes.Equal(gotRaw, payload) {
		t.Fatalf("RawDispatchEvent.Data mutated via input buffer: got %q", gotRaw)
	}

	unsub()
	if hasListeners[*RawDispatchEvent](c) {
		t.Fatal("expected hasListeners[*RawDispatchEvent] false after unsubscribe")
	}
}

func TestSingleDecodeHotEventsPreserveStateAndBeforeSnapshots(t *testing.T) {
	c, err := New("", WithSyncEvents(true))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	var (
		gotCreate   *MessageCreateEvent
		gotDelete   *MessageDeleteEvent
		gotMemAdd   *MemberAddEvent
		gotMemUpd   *MemberUpdateEvent
		gotMemRem   *MemberRemoveEvent
		gotVoiceUpd *VoiceStateUpdateEvent
	)
	On(c, func(e *MessageCreateEvent) { gotCreate = e })
	On(c, func(e *MessageDeleteEvent) { gotDelete = e })
	On(c, func(e *MemberAddEvent) { gotMemAdd = e })
	On(c, func(e *MemberUpdateEvent) { gotMemUpd = e })
	On(c, func(e *MemberRemoveEvent) { gotMemRem = e })
	On(c, func(e *VoiceStateUpdateEvent) { gotVoiceUpd = e })

	c.HandleRawDispatch(ctx, 1, "MESSAGE_CREATE", jsontext.Value(`{"id":"1","channel_id":"2","guild_id":"3","author":{"id":"4","username":"alice","discriminator":"0"},"content":"hi","timestamp":"2026-01-01T00:00:00Z","type":0}`))
	if gotCreate == nil || gotCreate.ShardID != 1 || gotCreate.Content() != "hi" {
		t.Fatalf("MESSAGE_CREATE mismatch: %+v", gotCreate)
	}

	c.HandleRawDispatch(ctx, 1, "MESSAGE_DELETE", jsontext.Value(`{"id":"1","channel_id":"2","guild_id":"3"}`))
	if gotDelete == nil || gotDelete.Message == nil || gotDelete.Message.Content() != "hi" {
		t.Fatalf("MESSAGE_DELETE lost cached Before snapshot: %+v", gotDelete)
	}

	c.HandleRawDispatch(ctx, 1, "GUILD_MEMBER_ADD", jsontext.Value(`{"guild_id":"3","user":{"id":"4","username":"alice","discriminator":"0"},"roles":["10"],"joined_at":"2026-01-01T00:00:00Z"}`))
	if gotMemAdd == nil || len(gotMemAdd.Data.Roles) != 1 {
		t.Fatalf("GUILD_MEMBER_ADD mismatch: %+v", gotMemAdd)
	}

	c.HandleRawDispatch(ctx, 1, "GUILD_MEMBER_UPDATE", jsontext.Value(`{"guild_id":"3","user":{"id":"4","username":"alice","discriminator":"0"},"roles":["10","20"]}`))
	if gotMemUpd == nil || gotMemUpd.Before == nil || len(gotMemUpd.Before.Data.Roles) != 1 || len(gotMemUpd.After.Data.Roles) != 2 || gotMemUpd.After.Data.JoinedAt.IsZero() {
		t.Fatalf("GUILD_MEMBER_UPDATE mismatch: %+v", gotMemUpd)
	}

	c.HandleRawDispatch(ctx, 1, "GUILD_MEMBER_REMOVE", jsontext.Value(`{"guild_id":"3","user":{"id":"4","username":"alice","discriminator":"0"}}`))
	if gotMemRem == nil || gotMemRem.Before == nil || len(gotMemRem.Before.Data.Roles) != 2 {
		t.Fatalf("GUILD_MEMBER_REMOVE mismatch: %+v", gotMemRem)
	}

	c.HandleRawDispatch(ctx, 1, "VOICE_STATE_UPDATE", jsontext.Value(`{"guild_id":"3","channel_id":"99","user_id":"4","session_id":"vs1"}`))
	c.HandleRawDispatch(ctx, 1, "VOICE_STATE_UPDATE", jsontext.Value(`{"guild_id":"3","channel_id":"100","user_id":"4","session_id":"vs1"}`))
	if gotVoiceUpd == nil || gotVoiceUpd.Before == nil || gotVoiceUpd.Before.ChannelID.ValueOr(0) != 99 || gotVoiceUpd.After.ChannelID.ValueOr(0) != 100 {
		t.Fatalf("VOICE_STATE_UPDATE Before/After mismatch: %+v", gotVoiceUpd)
	}
}

func BenchmarkEmitLockFree(b *testing.B) {
	c, err := New("", WithSyncEvents(true))
	if err != nil {
		b.Fatal(err)
	}
	On(c, func(*MessageCreateEvent) {})
	ev := &MessageCreateEvent{ShardID: 0}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			emit(c, ev)
		}
	})
}

func BenchmarkHandleGatewayDispatchMessageCreate(b *testing.B) {
	c, err := New("", WithSyncEvents(true))
	if err != nil {
		b.Fatal(err)
	}
	On(c, func(*MessageCreateEvent) {})
	ctx := context.Background()
	payload := jsontext.Value(`{"id":"123456789012345678","channel_id":"223456789012345678","guild_id":"323456789012345678","content":"hello world","timestamp":"2026-01-01T00:00:00Z","tts":false,"mention_everyone":false,"pinned":false,"type":0,"author":{"id":"423456789012345678","username":"alice","discriminator":"0"}}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.handleGatewayDispatch(ctx, 0, "MESSAGE_CREATE", payload)
	}
}

func TestOnceHandlerPrunedAfterFire(t *testing.T) {
	t.Run("direct", func(t *testing.T) {
		c, err := New("", WithSyncEvents(true))
		if err != nil {
			t.Fatal(err)
		}
		var count atomic.Int32
		Once(c, func(*MessageCreateEvent) {
			count.Add(1)
		})
		emit(c, &MessageCreateEvent{ShardID: 0})
		if count.Load() != 1 {
			t.Fatalf("once count = %d, want 1", count.Load())
		}
		if hasListeners[*MessageCreateEvent](c) {
			t.Fatal("expected fired Once listener to be pruned")
		}
		snap := c.handlerSnapshot.Load()
		if snap != nil && len((*snap)[reflect.TypeFor[*MessageCreateEvent]()]) != 0 {
			t.Fatalf("snapshot retained fired Once handler: len=%d", len((*snap)[reflect.TypeFor[*MessageCreateEvent]()]))
		}
	})

	t.Run("ordered pool", func(t *testing.T) {
		c, err := New("", WithOrderedChannelEvents(8))
		if err != nil {
			t.Fatal(err)
		}
		defer c.eventPool.Close()

		var persist, once atomic.Int32
		done := make(chan struct{}, 2)
		On(c, func(*MessageCreateEvent) {
			persist.Add(1)
			done <- struct{}{}
		})
		Once(c, func(*MessageCreateEvent) {
			once.Add(1)
		})

		ev := &MessageCreateEvent{Message: &Message{Data: types.MessageData{ChannelID: 55}}}
		emit(c, ev)
		<-done

		snap := c.handlerSnapshot.Load()
		typ := reflect.TypeFor[*MessageCreateEvent]()
		if snap == nil || len((*snap)[typ]) != 1 {
			t.Fatalf("ordered pool snapshot len = %d, want 1 persistent handler", len((*snap)[typ]))
		}

		emit(c, ev)
		<-done
		if persist.Load() != 2 || once.Load() != 1 {
			t.Fatalf("persist=%d once=%d, want 2/1", persist.Load(), once.Load())
		}
	})
}

func TestOnceHandlerNotConsumedOnOrderedOverflowDrop(t *testing.T) {
	warnHandler := &captureEventWarnHandler{}
	c, err := New("",
		WithMaxEventConcurrency(1),
		WithOrderedChannelOverflow(OrderedOverflowDrop),
		WithLogger(slog.New(warnHandler)),
	)
	if err != nil {
		t.Fatal(err)
	}

	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	On(c, func(*TypingStartEvent) {
		started <- struct{}{}
		<-gate
	})

	var onceCount atomic.Int32
	done := make(chan struct{}, 1)
	Once(c, func(*MessageCreateEvent) {
		onceCount.Add(1)
		done <- struct{}{}
	})

	emit(c, &TypingStartEvent{ShardID: 0})
	<-started

	// Semaphore is full, so this dispatch is dropped and must not consume the Once handler.
	emit(c, &MessageCreateEvent{ShardID: 0})
	if onceCount.Load() != 0 {
		t.Fatalf("dropped event still ran Once handler (%d)", onceCount.Load())
	}

	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for len(c.eventSem) > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(c.eventSem) > 0 {
		t.Fatal("timed out waiting for eventSem slot release")
	}

	// Subsequent dispatch executes the unconsumed Once handler and prunes it.
	emit(c, &MessageCreateEvent{ShardID: 0})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Once handler never fired after overflow drop")
	}
	if onceCount.Load() != 1 {
		t.Fatalf("onceCount = %d, want 1", onceCount.Load())
	}
	if hasListeners[*MessageCreateEvent](c) {
		t.Fatal("expected fired Once listener to be pruned after execution")
	}
}
