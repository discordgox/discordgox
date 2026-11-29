package rest

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseRouteAndCDN(t *testing.T) {
	recentMsg := snowflake.FromTime(time.Now().Add(-1 * time.Hour))
	oldMsg := snowflake.FromTime(time.Now().Add(-15 * 24 * time.Hour))

	rNew := ParseRoute(http.MethodDelete, "/channels/123456789012345678/messages/"+recentMsg.String())
	if rNew.BucketRoute != "/channels/:id/messages/:id" || rNew.MajorParam != "channels:123456789012345678" || rNew.IsBurst {
		t.Fatalf("unexpected recent delete route: %+v", rNew)
	}

	rOld := ParseRoute(http.MethodDelete, "/channels/123456789012345678/messages/"+oldMsg.String())
	if rOld.BucketRoute != "/channels/:id/messages/:id/delete-old" {
		t.Fatalf("expected /delete-old suffix for 15d old message, got %+v", rOld)
	}

	rReact := RouteMessageReactionOwn(http.MethodPut, 100, 200, "🔥")
	if rReact.BucketRoute != "/channels/:id/messages/:id/reactions/:reaction" {
		t.Fatalf("unexpected reaction route: %+v", rReact)
	}

	rBurst := RouteInteractionCallback(999, "tok_abc")
	if !rBurst.IsBurst || rBurst.MajorParam != "burst" || rBurst.BucketRoute != "/interactions/:id/:token/callback" {
		t.Fatalf("unexpected burst callback route: %+v", rBurst)
	}

	cdn := DefaultCDN()
	if got := cdn.AvatarURL(123, "a_deadbeef", &CDNOptions{Size: 512}); got != "https://cdn.discordapp.com/avatars/123/a_deadbeef.gif?size=512" {
		t.Fatalf("animated AvatarURL = %q", got)
	}
	if got := cdn.AvatarURL(123, "a_deadbeef", &CDNOptions{ForceStatic: true, Size: 256}); got != "https://cdn.discordapp.com/avatars/123/a_deadbeef.webp?size=256" {
		t.Fatalf("ForceStatic AvatarURL = %q", got)
	}
	if got := cdn.AvatarURL(175928847299117063, "", nil); !strings.HasPrefix(got, "https://cdn.discordapp.com/embed/avatars/") {
		t.Fatalf("empty hash should return default avatar URL, got %q", got)
	}
}

func TestRESTTokenNormalizationAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bot secret-token" {
			t.Errorf("Authorization = %q, want %q", r.Header.Get("Authorization"), "Bot secret-token")
		}
		if r.Method == http.MethodGet && r.Header.Get("Content-Type") != "" {
			t.Errorf("GET request must not send Content-Type, got %q", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("X-Audit-Log-Reason") != "spam%20cleanup" {
			t.Errorf("X-Audit-Log-Reason = %q", r.Header.Get("X-Audit-Log-Reason"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"42","username":"gobot","discriminator":"0"}`))
	}))
	defer srv.Close()

	c := New("Bot secret-token", WithBaseURL(srv.URL), WithRateLimitOffset(0))
	u, err := c.GetCurrentUser(context.Background(), WithReason("spam cleanup"))
	if err != nil {
		t.Fatalf("GetCurrentUser failed: %v", err)
	}
	if u.ID != 42 || u.Username != "gobot" {
		t.Fatalf("unexpected user: %+v", u)
	}
}

func TestRESTDynamicBucketQueueAndContextCancel(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("X-RateLimit-Bucket", "bucket-hash-xyz")
		w.Header().Set("X-RateLimit-Limit", "1")
		if n == 1 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset-After", "0.25")
		} else {
			w.Header().Set("X-RateLimit-Remaining", "1")
			w.Header().Set("X-RateLimit-Reset-After", "0.05")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"10","channel_id":"55","content":"ok","timestamp":"2026-01-01T00:00:00Z","tts":false,"mention_everyone":false,"pinned":false,"type":0}`))
	}))
	defer srv.Close()

	c := New("tok", WithBaseURL(srv.URL), WithRateLimitOffset(0))

	// First request learns bucket-hash-xyz and triggers remaining=0 reset=250ms.
	_, err := c.CreateMessage(context.Background(), 55, CreateMessageParams{Content: option.Some("one")})
	if err != nil {
		t.Fatalf("first CreateMessage failed: %v", err)
	}

	// Second request with short 30ms timeout must cancel immediately during bucket wait instead of sleeping 250ms.
	shortCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = c.CreateMessage(shortCtx, 55, CreateMessageParams{Content: option.Some("cancelled")})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed >= 150*time.Millisecond {
		t.Fatalf("cancelled request waited too long (%v), expected early exit", elapsed)
	}

	// Third request with fresh context succeeds once the 250ms reset elapses.
	msg, err := c.CreateMessage(context.Background(), 55, CreateMessageParams{Content: option.Some("two")})
	if err != nil || msg.Content != "ok" {
		t.Fatalf("third CreateMessage failed: msg=%+v err=%v", msg, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected exactly 2 server hits (cancelled request never sent), got %d", hits.Load())
	}
}

func TestREST429And502Retries(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	var rlEvents []RateLimitInfo

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		attempt := calls
		mu.Unlock()

		switch attempt {
		case 1:
			w.Header().Set("X-RateLimit-Global", "true")
			w.Header().Set("Retry-After", "0.02")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"You are being rate limited.","retry_after":0.02,"global":true}`))
		case 2:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	c := New("tok",
		WithBaseURL(srv.URL),
		WithRateLimitOffset(0),
		WithMaxRetries(3),
		WithOnRateLimit(func(info RateLimitInfo) {
			mu.Lock()
			rlEvents = append(rlEvents, info)
			mu.Unlock()
		}),
	)

	if err := c.TriggerTyping(context.Background(), 777); err != nil {
		t.Fatalf("TriggerTyping expected recovery after 429+502, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
	if len(rlEvents) == 0 || !rlEvents[0].Global {
		t.Fatalf("expected global RateLimitInfo callback, got %+v", rlEvents)
	}
}

func TestRESTMultipartAndAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/fail") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":50035,"message":"Invalid Form Body","errors":{"content":{"_errors":[{"code":"BASE_TYPE_MAX_LENGTH","message":"Must be 2000 or fewer."}]}}}`))
			return
		}

		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("ParseMultipartForm failed: %v", err)
		}
		payloadStr := r.FormValue("payload_json")
		var decoded map[string]any
		if err := jsonv2.Unmarshal([]byte(payloadStr), &decoded); err != nil {
			t.Fatalf("invalid payload_json %q: %v", payloadStr, err)
		}
		if decoded["content"] != "hello file" {
			t.Fatalf("payload_json content = %v", decoded["content"])
		}

		file, hdr, err := r.FormFile("files[0]")
		if err != nil {
			t.Fatalf("FormFile files[0] failed: %v", err)
		}
		defer file.Close()
		fileData, _ := io.ReadAll(file)
		if hdr.Filename != "hello.txt" || string(fileData) != "file-body" {
			t.Fatalf("unexpected uploaded file: name=%q data=%q", hdr.Filename, string(fileData))
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"99","channel_id":"10","content":"hello file","timestamp":"2026-01-01T00:00:00Z","tts":false,"mention_everyone":false,"pinned":false,"type":0}`))
	}))
	defer srv.Close()

	c := New("tok", WithBaseURL(srv.URL), WithRateLimitOffset(0))

	msg, err := c.CreateMessage(context.Background(), 10, CreateMessageParams{
		Content: option.Some("hello file"),
		Files: []File{
			{Name: "hello.txt", ContentType: "text/plain", Bytes: []byte("file-body")},
		},
	})
	if err != nil {
		t.Fatalf("CreateMessage multipart failed: %v", err)
	}
	if msg.ID != 99 {
		t.Fatalf("unexpected msg.ID = %d", msg.ID)
	}

	err = c.Do(context.Background(), Request{Route: ParseRoute(http.MethodPost, "/channels/10/fail")}, nil)
	var apiErr *types.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *types.APIError, got %T (%v)", err, err)
	}
	if apiErr.Code != types.ErrCodeInvalidFormBody || apiErr.HTTPStatus != 400 || !strings.Contains(apiErr.Error(), "BASE_TYPE_MAX_LENGTH") {
		t.Fatalf("unexpected APIError: %v", apiErr)
	}
}

func TestRateLimiterSweep(t *testing.T) {
	rl := NewRateLimiter(50, 0)
	route := RouteChannelMessages(http.MethodPost, 123)
	lease, err := rl.Acquire(context.Background(), route, "default", "http://example")
	if err != nil {
		t.Fatal(err)
	}
	hdr := make(http.Header)
	hdr.Set("X-RateLimit-Bucket", "abc")
	hdr.Set("X-RateLimit-Remaining", "5")
	hdr.Set("X-RateLimit-Reset-After", "0.01")
	lease.Release(hdr, 200, 0, false)

	time.Sleep(25 * time.Millisecond)
	hashes, buckets := rl.Sweep(10 * time.Millisecond)
	if hashes != 1 || buckets != 2 {
		t.Fatalf("Sweep = (%d, %d), want (1, 2)", hashes, buckets)
	}
	hashes2, buckets2 := rl.Sweep(10 * time.Millisecond)
	if hashes2 != 0 || buckets2 != 0 {
		t.Fatalf("second Sweep = (%d, %d), want (0, 0)", hashes2, buckets2)
	}
}

func TestRedactURLHidesWebhookAndInteractionTokens(t *testing.T) {
	for _, in := range []string{
		"https://discord.com/api/v10/webhooks/123/secrettoken/messages/@original",
		"https://discord.com/api/v10/interactions/123/secrettoken/callback",
	} {
		if out := redactURL(in); strings.Contains(out, "secrettoken") {
			t.Fatalf("redactURL(%q) = %q leaks token", in, out)
		}
	}
}

func TestParseSecondsHeaderIsBounded(t *testing.T) {
	if d := parseSecondsHeader("999999999"); d != maxParsedRetryAfter {
		t.Fatalf("parseSecondsHeader capped = %v, want %v", d, maxParsedRetryAfter)
	}
	if d := parseSecondsHeader("1.5"); d != 1500*time.Millisecond {
		t.Fatalf("parseSecondsHeader(1.5) = %v", d)
	}
	if d := parseSecondsHeader("NaN"); d != 0 {
		t.Fatalf("parseSecondsHeader(NaN) = %v", d)
	}
}

func TestEscapePathSegmentBlocksDotSegments(t *testing.T) {
	for _, in := range []string{".", ".."} {
		if out := escapePathSegment(in); out == in {
			t.Fatalf("escapePathSegment(%q) not escaped", in)
		}
	}
}

func TestGlobalBucketsPartitionedPerAuth(t *testing.T) {
	r := NewRateLimiter(1, 0)
	r.setGlobalReset("a", time.Now().Add(time.Hour))
	if gb := r.getGlobalBucket("b"); gb.remaining != 1 {
		t.Fatalf("auth partition b affected by partition a: remaining=%d", gb.remaining)
	}
}
