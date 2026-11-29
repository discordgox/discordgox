package router_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/discordgox/discordgox/router"
	"github.com/discordgox/discordgox/types"
)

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
