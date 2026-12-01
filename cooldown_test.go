package discord_test

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/types"
)

type cooldownWarnCapture struct {
	mu       sync.Mutex
	messages []string
}

func (h *cooldownWarnCapture) Enabled(_ context.Context, lvl slog.Level) bool {
	return lvl >= slog.LevelWarn
}

func (h *cooldownWarnCapture) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.messages = append(h.messages, r.Message)
	h.mu.Unlock()
	return nil
}

func (h *cooldownWarnCapture) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *cooldownWarnCapture) WithGroup(string) slog.Handler      { return h }

func TestCooldownMiddlewareBoundedEvictionPreservesRecentKeys(t *testing.T) {
	t.Parallel()

	var currentKey string
	mw := discord.CooldownMiddleware(time.Hour, func(*discord.InteractionContext) string {
		return currentKey
	})
	handler := mw(func(*discord.InteractionContext) error { return nil })

	// Insert 100,001 distinct keys; inserting key 100,000 triggers bounded eviction of the oldest ~10% (0..10,000).
	for i := range 100_001 {
		currentKey = strconv.Itoa(i)
		if err := handler(&discord.InteractionContext{}); err != nil {
			t.Fatalf("initial insert key %d failed: %v", i, err)
		}
	}

	// Recently active keys remain blocked.
	for _, key := range []string{"100000", "99999", "50000", "10005"} {
		currentKey = key
		if err := handler(&discord.InteractionContext{}); !errors.Is(err, discord.ErrCooldownActive) {
			t.Fatalf("recent key %s = %v, want ErrCooldownActive", key, err)
		}
	}

	// Oldest evicted keys are allowed again instead of wiping all 100k keys.
	for _, key := range []string{"0", "1", "100"} {
		currentKey = key
		if err := handler(&discord.InteractionContext{}); err != nil {
			t.Fatalf("expected evicted oldest key %s to succeed, got %v", key, err)
		}
	}

	// Verify small custom cap + logger emits a Warn log on live eviction.
	warnCap := &cooldownWarnCapture{}
	var smallKey string
	smallMW := discord.CooldownMiddlewareWithOptions(
		time.Hour,
		discord.WithCooldownMaxKeys(10),
		discord.WithCooldownLogger(slog.New(warnCap)),
		discord.WithCooldownKeyFunc(func(*discord.InteractionContext) string { return smallKey }),
	)(func(*discord.InteractionContext) error { return nil })

	for i := range 11 {
		smallKey = strconv.Itoa(i)
		if err := smallMW(&discord.InteractionContext{}); err != nil {
			t.Fatalf("small cap insert %d failed: %v", i, err)
		}
	}

	warnCap.mu.Lock()
	warnCount := len(warnCap.messages)
	warnCap.mu.Unlock()
	if warnCount != 1 {
		t.Fatalf("warn logs emitted on live eviction = %d, want 1", warnCount)
	}

	smallKey = "10"
	if err := smallMW(&discord.InteractionContext{}); !errors.Is(err, discord.ErrCooldownActive) {
		t.Fatalf("most recent small-cap key 10 = %v, want ErrCooldownActive", err)
	}
	smallKey = "0"
	if err := smallMW(&discord.InteractionContext{}); err != nil {
		t.Fatalf("oldest evicted small-cap key 0 = %v, want nil", err)
	}
}

func TestCooldownMiddlewareConcurrencyRace(t *testing.T) {
	t.Parallel()

	mw := discord.CooldownMiddlewareWithOptions(
		50*time.Millisecond,
		discord.WithCooldownMaxKeys(32),
		discord.WithCooldownKeyFunc(func(ic *discord.InteractionContext) string {
			return ic.CustomID()
		}),
	)(func(*discord.InteractionContext) error { return nil })

	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 100 {
				k := strconv.Itoa((worker*17 + i) % 64)
				ic := &discord.InteractionContext{
					Interaction: &discord.Interaction{
						Data: types.InteractionData{
							Type: types.InteractionTypeMessageComponent,
							Data: &types.InteractionPayloadData{CustomID: k},
						},
					},
				}
				err := mw(ic)
				if err != nil && !errors.Is(err, discord.ErrCooldownActive) {
					t.Errorf("unexpected error under concurrent cooldown: %v", err)
				}
			}
		}(g)
	}
	wg.Wait()
}

type mockCooldownStore struct {
	mu      sync.Mutex
	calls   []string
	allow   bool
	retryIn time.Duration
	err     error
}

func (m *mockCooldownStore) Allow(_ context.Context, key string, _ time.Duration) (bool, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, key)
	return m.allow, m.retryIn, m.err
}

func TestCooldownMiddlewareCustomStore(t *testing.T) {
	t.Parallel()

	store := &mockCooldownStore{allow: true}
	var nextCalls int
	mw := discord.CooldownMiddlewareWithOptions(
		time.Minute,
		discord.WithCooldownStore(store),
		discord.WithCooldownKeyFunc(func(*discord.InteractionContext) string { return "custom:key" }),
	)(func(*discord.InteractionContext) error {
		nextCalls++
		return nil
	})

	if err := mw(&discord.InteractionContext{}); err != nil {
		t.Fatalf("allowed custom store failed: %v", err)
	}
	if nextCalls != 1 {
		t.Fatalf("nextCalls = %d, want 1", nextCalls)
	}

	store.mu.Lock()
	store.allow = false
	store.retryIn = 12 * time.Second
	store.mu.Unlock()

	if err := mw(&discord.InteractionContext{}); !errors.Is(err, discord.ErrCooldownActive) {
		t.Fatalf("denied custom store = %v, want ErrCooldownActive", err)
	}
	if nextCalls != 1 {
		t.Fatalf("next should not run when CooldownStore denies, got %d", nextCalls)
	}

	wantErr := errors.New("redis unavailable")
	store.mu.Lock()
	store.err = wantErr
	store.mu.Unlock()

	if err := mw(&discord.InteractionContext{}); !errors.Is(err, wantErr) {
		t.Fatalf("store error = %v, want %v", err, wantErr)
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.calls) != 3 || store.calls[0] != "custom:key" {
		t.Fatalf("store calls = %v, want 3 calls for custom:key", store.calls)
	}
}
