package router_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/router"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signWebhookRequest(req *http.Request, priv ed25519.PrivateKey, ts string, body []byte) {
	msg := make([]byte, len(ts)+len(body))
	copy(msg, ts)
	copy(msg[len(ts):], body)
	sig := ed25519.Sign(priv, msg)
	req.Header.Set(router.HeaderTimestamp, ts)
	req.Header.Set(router.HeaderSignature, hex.EncodeToString(sig))
}

func TestEd25519VerifyAndWebhookLifecycle(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubHex := hex.EncodeToString(pub)

	if _, err := router.ParsePublicKey("not-hex"); !errors.Is(err, router.ErrInvalidPublicKey) {
		t.Fatalf("ParsePublicKey(bad) = %v, want ErrInvalidPublicKey", err)
	}
	if _, err := router.NewWebhookHandler("short", func(context.Context, types.InteractionData, *router.WebhookResponder) error { return nil }); !errors.Is(err, router.ErrInvalidPublicKey) {
		t.Fatalf("NewWebhookHandler(short) = %v, want ErrInvalidPublicKey", err)
	}

	h, err := router.NewWebhookHandler(pubHex, func(_ context.Context, inter types.InteractionData, resp *router.WebhookResponder) error {
		switch inter.Data.CustomID {
		case "json_btn":
			return resp.WriteCallback(types.InteractionCallbackResponse{
				Type: types.InteractionCallbackChannelMessageWithSource,
				Data: &types.InteractionCallbackData{Content: option.Some("ok-json")},
			}, nil, false)

		case "file_btn":
			return resp.WriteCallback(types.InteractionCallbackResponse{
				Type: types.InteractionCallbackChannelMessageWithSource,
				Data: &types.InteractionCallbackData{Content: option.Some("ok-file")},
			}, []rest.File{{Name: "hello.txt", ContentType: "text/plain", Bytes: []byte("world")}}, false)

		case "with_resp_btn":
			err := resp.WriteCallback(types.InteractionCallbackResponse{
				Type: types.InteractionCallbackChannelMessageWithSource,
			}, nil, true)
			if !errors.Is(err, router.ErrNeedsRESTCallback) {
				return err
			}
			// Returning nil leaves written=false -> HTTP 202 Accepted.
			return nil

		default:
			return errors.New("boom")
		}
	}, router.WithMaxBodyBytes(512))
	if err != nil {
		t.Fatalf("NewWebhookHandler: %v", err)
	}

	t.Run("method not allowed", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/interactions", nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET status = %d, want 405", rec.Code)
		}
	})

	t.Run("missing and tampered signatures return 401", func(t *testing.T) {
		t.Parallel()
		freshTS := strconv.FormatInt(time.Now().Unix(), 10)
		tamperedTS := strconv.FormatInt(time.Now().Unix()+1, 10)
		body := []byte(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("missing sig status = %d, want 401", rec.Code)
		}

		// Valid sig with tampered body.
		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(append(body, ' ')))
		signWebhookRequest(req2, priv, freshTS, body)
		h.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("tampered body status = %d, want 401", rec2.Code)
		}

		// Valid sig with tampered timestamp.
		rec3 := httptest.NewRecorder()
		req3 := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		signWebhookRequest(req3, priv, freshTS, body)
		req3.Header.Set(router.HeaderTimestamp, tamperedTS)
		h.ServeHTTP(rec3, req3)
		if rec3.Code != http.StatusUnauthorized {
			t.Fatalf("tampered timestamp status = %d, want 401", rec3.Code)
		}
	})

	t.Run("oversized body returns 413", func(t *testing.T) {
		t.Parallel()
		bigBody := bytes.Repeat([]byte("a"), 600)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(bigBody))
		signWebhookRequest(req, priv, strconv.FormatInt(time.Now().Unix(), 10), bigBody)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized status = %d, want 413", rec.Code)
		}
	})

	t.Run("ping handshake returns type 1", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		signWebhookRequest(req, priv, strconv.FormatInt(time.Now().Unix(), 10), body)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PING status = %d, want 200", rec.Code)
		}
		if strings.TrimSpace(rec.Body.String()) != `{"type":1}` {
			t.Fatalf("PING body = %q", rec.Body.String())
		}
	})

	t.Run("direct json callback and multipart callback and withResponse 202", func(t *testing.T) {
		t.Parallel()

		makePost := func(customID string) *httptest.ResponseRecorder {
			body := []byte(`{"id":"10","application_id":"2","type":3,"token":"tok","version":1,"data":{"custom_id":"` + customID + `","component_type":2}}`)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
			signWebhookRequest(req, priv, strconv.FormatInt(time.Now().Unix(), 10), body)
			h.ServeHTTP(rec, req)
			return rec
		}

		recJSON := makePost("json_btn")
		if recJSON.Code != http.StatusOK {
			t.Fatalf("json status = %d, want 200", recJSON.Code)
		}
		var cb types.InteractionCallbackResponse
		if err := jsonv2.Unmarshal(recJSON.Body.Bytes(), &cb); err != nil {
			t.Fatalf("unmarshal json cb: %v", err)
		}
		if cb.Data == nil || cb.Data.Content.ValueOr("") != "ok-json" {
			t.Fatalf("cb = %+v", cb)
		}

		recFile := makePost("file_btn")
		if recFile.Code != http.StatusOK {
			t.Fatalf("multipart status = %d, want 200", recFile.Code)
		}
		mediaType, params, err := mime.ParseMediaType(recFile.Header().Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			t.Fatalf("Content-Type = %q (%v)", recFile.Header().Get("Content-Type"), err)
		}
		mr := multipart.NewReader(bytes.NewReader(recFile.Body.Bytes()), params["boundary"])
		sawFile := false
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("multipart NextPart: %v", err)
			}
			b, _ := io.ReadAll(part)
			if part.FormName() == "files[0]" && string(b) == "world" {
				sawFile = true
			}
		}
		if !sawFile {
			t.Fatal("missing uploaded files[0] in webhook multipart response")
		}

		recWithResp := makePost("with_resp_btn")
		if recWithResp.Code != http.StatusAccepted {
			t.Fatalf("withResponse status = %d, want 202", recWithResp.Code)
		}

		recErr := makePost("boom_btn")
		if recErr.Code != http.StatusInternalServerError {
			t.Fatalf("error status = %d, want 500", recErr.Code)
		}
	})

	t.Run("timestamp skew check rejects stale signatures", func(t *testing.T) {
		t.Parallel()
		skewH, err := router.NewWebhookHandler(pubHex, func(_ context.Context, _ types.InteractionData, _ *router.WebhookResponder) error {
			return nil
		}, router.WithMaxTimestampSkew(time.Minute))
		if err != nil {
			t.Fatalf("NewWebhookHandler: %v", err)
		}

		body := []byte(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`)
		recStale := httptest.NewRecorder()
		reqStale := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		staleTS := strconv.FormatInt(time.Now().Add(-5*time.Minute).Unix(), 10)
		signWebhookRequest(reqStale, priv, staleTS, body)
		skewH.ServeHTTP(recStale, reqStale)
		if recStale.Code != http.StatusUnauthorized {
			t.Fatalf("stale timestamp status = %d, want 401", recStale.Code)
		}

		recFresh := httptest.NewRecorder()
		reqFresh := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		freshTS := strconv.FormatInt(time.Now().Unix(), 10)
		signWebhookRequest(reqFresh, priv, freshTS, body)
		skewH.ServeHTTP(recFresh, reqFresh)
		if recFresh.Code != http.StatusOK {
			t.Fatalf("fresh timestamp status = %d, want 200", recFresh.Code)
		}
	})

	t.Run("default replay window rejects stale and negative opt-out allows it", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`)
		defaultH, err := router.NewWebhookHandler(pubHex, func(_ context.Context, _ types.InteractionData, _ *router.WebhookResponder) error {
			return nil
		})
		if err != nil {
			t.Fatalf("NewWebhookHandler default: %v", err)
		}
		recStale := httptest.NewRecorder()
		reqStale := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		signWebhookRequest(reqStale, priv, "1700000000", body)
		defaultH.ServeHTTP(recStale, reqStale)
		if recStale.Code != http.StatusUnauthorized {
			t.Fatalf("default handler stale timestamp status = %d, want 401", recStale.Code)
		}

		noSkewH, err := router.NewWebhookHandler(pubHex, func(_ context.Context, _ types.InteractionData, _ *router.WebhookResponder) error {
			return nil
		}, router.WithMaxTimestampSkew(-1))
		if err != nil {
			t.Fatalf("NewWebhookHandler(-1): %v", err)
		}
		recOptOut := httptest.NewRecorder()
		reqOptOut := httptest.NewRequest(http.MethodPost, "/interactions", bytes.NewReader(body))
		signWebhookRequest(reqOptOut, priv, "1700000000", body)
		noSkewH.ServeHTTP(recOptOut, reqOptOut)
		if recOptOut.Code != http.StatusOK {
			t.Fatalf("opt-out(-1) stale timestamp status = %d, want 200", recOptOut.Code)
		}
	})
}

func TestPatternMatcherSpecificityAndParams(t *testing.T) {
	t.Parallel()

	invalidPatterns := []string{
		"",
		"ticket:",
		"ticket::close",
		"ticket:*:close",
		"ticket:{rest...}:end",
		"ticket:{unclosed",
		"ticket:}",
		"ticket:{}",
		"ticket:{...}",
		"ticket:pre{id}",
	}
	for _, pat := range invalidPatterns {
		if _, err := router.CompilePattern(pat); err == nil {
			t.Fatalf("CompilePattern(%q) unexpectedly succeeded", pat)
		}
	}

	m := router.NewMatcher[string]()
	m.MustAdd("ticket:*", "catch_all")
	m.MustAdd("ticket:{rest...}", "catch_rest")
	m.MustAdd("ticket:{id}", "by_id")
	m.MustAdd("ticket:{id}:confirm", "by_id_confirm")
	m.MustAdd("ticket:close", "exact_close")
	m.MustAdd("tickets/:guild/:id/close", "slash_colon")

	if h, _, ok := m.Match("ticket:close"); !ok || h != "exact_close" {
		t.Fatalf("Match(ticket:close) = (%q, %v), want exact_close (and must NOT confuse :close as param)", h, ok)
	}
	if h, _, ok := m.Match("ticket:open"); !ok || h != "by_id" {
		t.Fatalf("Match(ticket:open) = (%q, %v), want by_id", h, ok)
	}
	if h, params, ok := m.Match("ticket:987654321012345678"); !ok || h != "by_id" {
		t.Fatalf("Match(ticket:snowflake) = (%q, %v)", h, ok)
	} else if id, ok := params.Snowflake("id"); !ok || id != snowflake.ID(987654321012345678) {
		t.Fatalf("Snowflake(id) = (%v, %v)", id, ok)
	}

	if h, params, ok := m.Match("ticket:42:confirm"); !ok || h != "by_id_confirm" {
		t.Fatalf("Match(ticket:42:confirm) = (%q, %v), want by_id_confirm", h, ok)
	} else if n, ok := params.Int("id"); !ok || n != 42 {
		t.Fatalf("Int(id) = (%d, %v)", n, ok)
	}

	if h, params, ok := m.Match("tickets/111/222/close"); !ok || h != "slash_colon" {
		t.Fatalf("Match(tickets/111/222/close) = (%q, %v)", h, ok)
	} else if params.Value("guild") != "111" || params.Value("id") != "222" {
		t.Fatalf("slash_colon params = %+v", params)
	}

	// Unregistered multi-segment falling into catch-all added first ("ticket:*").
	if h, params, ok := m.Match("ticket:foo:bar:baz"); !ok || h != "catch_all" {
		t.Fatalf("Match(ticket:foo:bar:baz) = (%q, %v), want catch_all", h, ok)
	} else if params.Value("*") != "foo:bar:baz" {
		t.Fatalf("catch-all value = %q", params.Value("*"))
	}

	if _, _, ok := m.Match("completely:unknown"); ok {
		t.Fatal("expected unknown custom_id not to match")
	}

	m.MustAdd("ticket:{id}", "by_id_updated")
	if h, params, ok := m.Match("ticket:42"); !ok || h != "by_id_updated" || params.Value("id") != "42" {
		t.Fatalf("Match(ticket:42) after re-register = (%q, %+v, %v), want by_id_updated", h, params, ok)
	}
}

type panicOnReadBody struct{}

func (panicOnReadBody) Read([]byte) (int, error) {
	panic("body should not be read on invalid header")
}

func (panicOnReadBody) Close() error { return nil }

func TestVerifyRequestRejectsBadHexBeforeReadingBody(t *testing.T) {
	t.Parallel()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	req := httptest.NewRequest(http.MethodPost, "/", panicOnReadBody{})
	req.Header.Set(router.HeaderTimestamp, strconv.FormatInt(time.Now().Unix(), 10))
	req.Header.Set(router.HeaderSignature, "not-valid-hex")

	_, err := router.VerifyRequest(httptest.NewRecorder(), req, pub, 0)
	if !errors.Is(err, router.ErrInvalidSignature) {
		t.Fatalf("VerifyRequest = %v, want ErrInvalidSignature", err)
	}
}

func TestWebhookHandlerRejectsStaleTimestampBeforeReadingBody(t *testing.T) {
	t.Parallel()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	h, err := router.NewWebhookHandler(
		hex.EncodeToString(pub),
		func(context.Context, types.InteractionData, *router.WebhookResponder) error {
			return nil
		},
		router.WithMaxTimestampSkew(time.Minute),
	)
	if err != nil {
		t.Fatalf("NewWebhookHandler: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/interactions", panicOnReadBody{})
	req.Header.Set(router.HeaderTimestamp, strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10))
	req.Header.Set(router.HeaderSignature, hex.EncodeToString(make([]byte, ed25519.SignatureSize)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestWebhookHandlerRejectsOverflowTimestampBeforeReadingBody(t *testing.T) {
	t.Parallel()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	h, err := router.NewWebhookHandler(
		hex.EncodeToString(pub),
		func(context.Context, types.InteractionData, *router.WebhookResponder) error {
			return nil
		},
		router.WithMaxTimestampSkew(time.Minute),
	)
	if err != nil {
		t.Fatalf("NewWebhookHandler: %v", err)
	}
	for _, ts := range []string{"20000000000", strconv.FormatInt(math.MaxInt64, 10), "-20000000000"} {
		req := httptest.NewRequest(http.MethodPost, "/interactions", panicOnReadBody{})
		req.Header.Set(router.HeaderTimestamp, ts)
		req.Header.Set(router.HeaderSignature, hex.EncodeToString(make([]byte, ed25519.SignatureSize)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("timestamp %q status = %d, want 401", ts, rec.Code)
		}
	}
}

func TestVerifyRequestAcceptsWhitespaceTrimmedSignature(t *testing.T) {
	t.Parallel()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	body := []byte(`{"id":"1","type":1}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	signWebhookRequest(req, priv, ts, body)
	req.Header.Set(router.HeaderSignature, "  "+req.Header.Get(router.HeaderSignature)+"\t ")

	got, err := router.VerifyRequest(httptest.NewRecorder(), req, pub, 0)
	if err != nil {
		t.Fatalf("VerifyRequest: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("VerifyRequest body = %q, want %q", got, body)
	}
}
