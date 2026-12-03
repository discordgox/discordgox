package oauth2

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestMemoryTokenStoreCRUDCloneBoundedAndSweep(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := NewMemoryTokenStore(3)

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := st.Set(ctx, "k1", Token{
		AccessToken: "a1",
		Scopes:      types.OAuth2ScopeList{types.ScopeIdentify},
		ExpiresAt:   now.Add(-time.Minute), // expired & unrefreshable
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Set(ctx, "k2", Token{
		AccessToken:  "a2",
		RefreshToken: "r2",
		ExpiresAt:    now.Add(-time.Minute), // expired but refreshable (kept by SweepExpired)
	}); err != nil {
		t.Fatal(err)
	}

	got, ok, err := st.Get(ctx, "k1")
	if err != nil || !ok {
		t.Fatalf("Get(k1) = (%+v, %v, %v)", got, ok, err)
	}
	got.Scopes[0] = types.ScopeEmail
	got2, _, _ := st.Get(ctx, "k1")
	if got2.Scopes[0] != types.ScopeIdentify {
		t.Fatal("MemoryTokenStore.Get/Set did not isolate Scopes slice")
	}

	if removed := st.SweepExpired(now); removed != 1 {
		t.Fatalf("SweepExpired removed %d, want 1 (unrefreshable k1 only)", removed)
	}
	if st.Len() != 1 {
		t.Fatalf("Len after sweep = %d, want 1", st.Len())
	}

	// Capacity eviction keeps most recent entries.
	_ = st.Set(ctx, "k3", Token{AccessToken: "a3"})
	_ = st.Set(ctx, "k4", Token{AccessToken: "a4"})
	// Access k2 so k3 becomes LRU, then add k5 -> evicts k3.
	_, _, _ = st.Get(ctx, "k2")
	_ = st.Set(ctx, "k5", Token{AccessToken: "a5"})
	if _, ok, _ := st.Get(ctx, "k3"); ok {
		t.Fatal("expected LRU k3 to be evicted")
	}
	if _, ok, _ := st.Get(ctx, "k2"); !ok {
		t.Fatal("expected recently touched k2 to stay")
	}

	// Concurrent -race safety.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 50 {
				k := "w-" + strconv.Itoa((worker*13+i)%10)
				_ = st.Set(ctx, k, Token{AccessToken: "tok"})
				_, _, _ = st.Get(ctx, k)
				if i%5 == 0 {
					_ = st.Delete(ctx, k)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestClientTokenForAutoRefreshAndSingleFlight(t *testing.T) {
	t.Parallel()

	var refreshCalls atomic.Int32
	gate := make(chan struct{})
	refreshStarted := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v10/oauth2/token" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		refreshCalls.Add(1)
		select {
		case refreshStarted <- struct{}{}:
		default:
		}
		<-gate
		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"access_token":  "fresh-tok",
			"token_type":    "Bearer",
			"expires_in":    3600,
			"refresh_token": "fresh-ref",
			"scope":         "identify",
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	store := NewMemoryTokenStore(100)
	c, err := New(
		snowflake.ID(42),
		"sec",
		WithTokenStore(store),
		WithClock(func() time.Time { return now }),
		WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if _, err := c.TokenFor(ctx, "missing"); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("missing TokenFor = %v, want ErrTokenNotFound", err)
	}

	// Unrefreshable expired token returns ErrTokenExpired.
	if err := c.SaveToken(ctx, "u-unrefreshable", Token{
		AccessToken: "old",
		ExpiresAt:   now.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.TokenFor(ctx, "u-unrefreshable"); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("unrefreshable TokenFor = %v, want ErrTokenExpired", err)
	}

	// Expired refreshable token triggers single-flight refresh across 8 concurrent callers.
	if err := c.SaveToken(ctx, "u1", Token{
		AccessToken:  "stale-tok",
		RefreshToken: "stale-ref",
		ExpiresAt:    now.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	results := make([]Token, 8)
	errs := make([]error, 8)
	start := make(chan struct{})
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = c.TokenFor(ctx, "u1")
		}(i)
	}
	close(start)

	<-refreshStarted
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if calls := refreshCalls.Load(); calls != 1 {
		t.Fatalf("concurrent TokenFor called /oauth2/token %d times, want 1", calls)
	}
	for i := range 8 {
		if errs[i] != nil || results[i].AccessToken != "fresh-tok" {
			t.Fatalf("caller %d got (%+v, %v), want fresh-tok", i, results[i], errs[i])
		}
	}

	// Subsequent call hits fresh stored token without calling /oauth2/token.
	tok2, err := c.TokenFor(ctx, "u1")
	if err != nil || tok2.AccessToken != "fresh-tok" || refreshCalls.Load() != 1 {
		t.Fatalf("subsequent TokenFor = (%+v, %v), calls=%d", tok2, err, refreshCalls.Load())
	}

	// Without TokenStore configured, SaveToken returns ErrNoTokenStore.
	noStoreClient, err := New(snowflake.ID(43), "sec")
	if err != nil {
		t.Fatal(err)
	}
	if err := noStoreClient.SaveToken(ctx, "k", Token{AccessToken: "a"}); !errors.Is(err, ErrNoTokenStore) {
		t.Fatalf("SaveToken without store = %v, want ErrNoTokenStore", err)
	}
}

type hookTokenStore struct {
	base     TokenStore
	getCalls atomic.Int32
	onGet    func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error)
}

func (h *hookTokenStore) Get(ctx context.Context, key string) (Token, bool, error) {
	n := int(h.getCalls.Add(1))
	next := func() (Token, bool, error) {
		return h.base.Get(ctx, key)
	}
	if h.onGet != nil {
		return h.onGet(ctx, key, n, next)
	}
	return next()
}

func (h *hookTokenStore) Set(ctx context.Context, key string, tok Token) error {
	return h.base.Set(ctx, key, tok)
}

func (h *hookTokenStore) Delete(ctx context.Context, key string) error {
	return h.base.Delete(ctx, key)
}

func TestTokenForDoesNotResurrectOrClobberConcurrentMutations(t *testing.T) {
	t.Parallel()

	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"access_token":  "refreshed-acc",
			"token_type":    "Bearer",
			"expires_in":    3600,
			"refresh_token": "refreshed-ref",
			"scope":         "identify",
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	newTestClient := func(store TokenStore) *Client {
		c, err := New(
			snowflake.ID(99),
			"sec",
			WithTokenStore(store),
			WithClock(func() time.Time { return now }),
			WithRESTOptions(rest.WithBaseURL(srv.URL+"/api"), rest.WithDisableRateLimiter(true)),
		)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	expiredRefreshable := Token{
		AccessToken:  "old-acc",
		RefreshToken: "old-ref",
		ExpiresAt:    now.Add(-time.Minute),
	}
	ctx := context.Background()

	// 1. Pre-refresh DeleteToken: returns ErrTokenNotFound, 0 HTTP calls, key stays absent.
	base1 := NewMemoryTokenStore(10)
	_ = base1.Set(ctx, "k", expiredRefreshable)
	hook1 := &hookTokenStore{
		base: base1,
		onGet: func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error) {
			if call == 2 {
				_ = base1.Delete(ctx, key)
			}
			return next()
		},
	}
	if _, err := newTestClient(hook1).TokenFor(ctx, "k"); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("pre-refresh delete err = %v, want ErrTokenNotFound", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refresh calls on pre-refresh delete, got %d", refreshCalls.Load())
	}
	if _, ok, _ := base1.Get(ctx, "k"); ok {
		t.Fatal("expected deleted token to stay absent")
	}

	// 2. Pre-refresh replacement with non-refreshable expired token: returns ErrTokenExpired, 0 HTTP calls, preserves replacement.
	base2 := NewMemoryTokenStore(10)
	_ = base2.Set(ctx, "k", expiredRefreshable)
	hook2 := &hookTokenStore{
		base: base2,
		onGet: func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error) {
			if call == 2 {
				_ = base2.Set(ctx, key, Token{
					AccessToken: "unrefreshable",
					ExpiresAt:   now.Add(-time.Minute),
				})
			}
			return next()
		},
	}
	if _, err := newTestClient(hook2).TokenFor(ctx, "k"); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("pre-refresh non-refreshable replace err = %v, want ErrTokenExpired", err)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refresh calls on non-refreshable replace, got %d", refreshCalls.Load())
	}
	if got, ok, _ := base2.Get(ctx, "k"); !ok || got.AccessToken != "unrefreshable" {
		t.Fatalf("store token = (%+v, %v), want unrefreshable", got, ok)
	}

	// 3. Pre-refresh store Get error: returns store error, 0 HTTP calls.
	storeErr := errors.New("backend read failed")
	base3 := NewMemoryTokenStore(10)
	_ = base3.Set(ctx, "k", expiredRefreshable)
	hook3 := &hookTokenStore{
		base: base3,
		onGet: func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error) {
			if call == 2 {
				return Token{}, false, storeErr
			}
			return next()
		},
	}
	if _, err := newTestClient(hook3).TokenFor(ctx, "k"); !errors.Is(err, storeErr) {
		t.Fatalf("pre-refresh Get error = %v, want %v", err, storeErr)
	}
	if refreshCalls.Load() != 0 {
		t.Fatalf("expected 0 refresh calls on Get error, got %d", refreshCalls.Load())
	}

	// 4. DeleteToken during in-flight HTTP refresh: returns ErrTokenNotFound and does NOT resurrect key.
	base4 := NewMemoryTokenStore(10)
	_ = base4.Set(ctx, "k", expiredRefreshable)
	hook4 := &hookTokenStore{
		base: base4,
		onGet: func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error) {
			if call == 3 {
				_ = base4.Delete(ctx, key)
			}
			return next()
		},
	}
	if _, err := newTestClient(hook4).TokenFor(ctx, "k"); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("in-flight delete err = %v, want ErrTokenNotFound", err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 refresh call, got %d", refreshCalls.Load())
	}
	if _, ok, _ := base4.Get(ctx, "k"); ok {
		t.Fatal("TokenFor resurrected deleted token after in-flight DeleteToken")
	}

	// 5. SaveToken with new valid token during in-flight HTTP refresh: returns new token without clobbering store.
	base5 := NewMemoryTokenStore(10)
	_ = base5.Set(ctx, "k", expiredRefreshable)
	hook5 := &hookTokenStore{
		base: base5,
		onGet: func(ctx context.Context, key string, call int, next func() (Token, bool, error)) (Token, bool, error) {
			if call == 3 {
				_ = base5.Set(ctx, key, Token{
					AccessToken:  "newer-valid",
					RefreshToken: "newer-ref",
					ExpiresAt:    now.Add(time.Hour),
				})
			}
			return next()
		},
	}
	tok5, err := newTestClient(hook5).TokenFor(ctx, "k")
	if err != nil || tok5.AccessToken != "newer-valid" {
		t.Fatalf("in-flight valid replacement TokenFor = (%+v, %v), want newer-valid", tok5, err)
	}
	if refreshCalls.Load() != 2 {
		t.Fatalf("expected 2 total refresh calls, got %d", refreshCalls.Load())
	}
	if got, ok, _ := base5.Get(ctx, "k"); !ok || got.AccessToken != "newer-valid" {
		t.Fatalf("store token was clobbered: (%+v, %v), want newer-valid", got, ok)
	}
}
