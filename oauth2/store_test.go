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
