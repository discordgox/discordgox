package router

import (
	"context"
	"crypto/ed25519"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

var (
	// ErrHTTPWindowClosed indicates the synchronous HTTP request already completed
	// and subsequent responses must be sent via Discord REST.
	ErrHTTPWindowClosed = errors.New("router: http interaction response window already closed")
	// ErrNeedsRESTCallback indicates with_response=true was requested, which is only
	// supported via Discord's POST /interactions/{id}/{token}/callback REST endpoint.
	ErrNeedsRESTCallback = errors.New("router: with_response requires REST interaction callback")
	// ErrAlreadyResponded indicates a synchronous HTTP webhook response was already written.
	ErrAlreadyResponded = errors.New("router: webhook interaction already responded")
	// ErrStaleTimestamp indicates the X-Signature-Timestamp header fell outside the allowed skew window.
	ErrStaleTimestamp = errors.New("router: webhook signature timestamp outside allowed skew")
)

// DispatchFunc handles a verified non-PING HTTP webhook interaction.
type DispatchFunc func(ctx context.Context, inter types.InteractionData, resp *WebhookResponder) error

// WebhookResponder writes a single synchronous HTTP Interaction Callback response
// directly onto the HTTP webhook connection.
type WebhookResponder struct {
	w       http.ResponseWriter
	mu      sync.Mutex
	written bool
	closed  bool
}

// WriteCallback writes cb (and optional multipart files) directly to the HTTP response
// when inside the synchronous request window and withResponse is false.
func (r *WebhookResponder) WriteCallback(cb types.InteractionCallbackResponse, files []rest.File, withResponse bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.written {
		return ErrAlreadyResponded
	}
	if r.closed {
		return ErrHTTPWindowClosed
	}
	if withResponse {
		return ErrNeedsRESTCallback
	}

	var (
		body        []byte
		contentType string
		err         error
	)
	if len(files) > 0 {
		body, contentType, err = rest.EncodeMultipart(cb, files)
		if err != nil {
			return fmt.Errorf("router: encode multipart callback: %w", err)
		}
	} else {
		body, err = jsonv2.Marshal(cb)
		if err != nil {
			return fmt.Errorf("router: marshal json callback: %w", err)
		}
		contentType = "application/json; charset=utf-8"
	}

	r.w.Header().Set("Content-Type", contentType)
	r.w.WriteHeader(http.StatusOK)
	if _, err := r.w.Write(body); err != nil {
		r.written = true
		return err
	}
	r.written = true
	return nil
}

func (r *WebhookResponder) closeWindow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return r.written
}

// WebhookOption configures WebhookHandler.
type WebhookOption func(*webhookConfig)

type webhookConfig struct {
	maxBodyBytes     int64
	maxTimestampSkew time.Duration
	logger           *slog.Logger
	onError          func(*http.Request, error)
}

// WithMaxBodyBytes bounds the maximum accepted webhook HTTP request body size.
func WithMaxBodyBytes(n int64) WebhookOption {
	return func(c *webhookConfig) {
		if n > 0 {
			c.maxBodyBytes = n
		}
	}
}

// DefaultMaxTimestampSkew enforces a 5-minute replay protection window on webhook
// signatures by default (use WithMaxTimestampSkew(-1) to explicitly disable in offline tests).
const DefaultMaxTimestampSkew = 5 * time.Minute

// WithMaxTimestampSkew rejects signed webhook requests whose X-Signature-Timestamp
// differs from server time by more than d (replay-window protection). Passing d < 0
// explicitly disables timestamp skew verification.
func WithMaxTimestampSkew(d time.Duration) WebhookOption {
	return func(c *webhookConfig) {
		if d < 0 {
			c.maxTimestampSkew = 0
		} else if d > 0 {
			c.maxTimestampSkew = d
		}
	}
}

// WithLogger attaches a structured logger to WebhookHandler.
func WithLogger(logger *slog.Logger) WebhookOption {
	return func(c *webhookConfig) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithErrorHandler registers a callback invoked when webhook dispatch returns an error.
func WithErrorHandler(fn func(*http.Request, error)) WebhookOption {
	return func(c *webhookConfig) {
		c.onError = fn
	}
}

// WebhookHandler implements http.Handler for Discord HTTP Interactions endpoints,
// handling Ed25519 signature verification, PING handshakes, and interaction dispatch.
type WebhookHandler struct {
	pubKey           ed25519.PublicKey
	dispatch         DispatchFunc
	maxBodyBytes     int64
	maxTimestampSkew time.Duration
	logger           *slog.Logger
	onError          func(*http.Request, error)
}

// NewWebhookHandler constructs an http.Handler verifying Ed25519 signatures using
// publicKeyHex and forwarding parsed interactions to dispatch.
func NewWebhookHandler(publicKeyHex string, dispatch DispatchFunc, opts ...WebhookOption) (*WebhookHandler, error) {
	pubKey, err := ParsePublicKey(publicKeyHex)
	if err != nil {
		return nil, err
	}
	if dispatch == nil {
		return nil, errors.New("router: dispatch function is required")
	}

	cfg := webhookConfig{
		maxBodyBytes:     DefaultMaxBodyBytes,
		maxTimestampSkew: DefaultMaxTimestampSkew,
		logger:           slog.New(slog.DiscardHandler),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.logger == nil {
		cfg.logger = slog.New(slog.DiscardHandler)
	}

	return &WebhookHandler{
		pubKey:           pubKey,
		dispatch:         dispatch,
		maxBodyBytes:     cfg.maxBodyBytes,
		maxTimestampSkew: cfg.maxTimestampSkew,
		logger:           cfg.logger,
		onError:          cfg.onError,
	}, nil
}

// ServeHTTP verifies Discord's Ed25519 signature, handles PING (type 1), and dispatches
// valid interactions. Unresponded dispatches (e.g. async REST callbacks) receive 202 Accepted.
func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if h.maxTimestampSkew > 0 {
		if rawTS := r.Header.Get(HeaderTimestamp); rawTS != "" {
			tsSec, parseErr := strconv.ParseInt(rawTS, 10, 64)
			if parseErr != nil {
				http.Error(w, ErrStaleTimestamp.Error(), http.StatusUnauthorized)
				return
			}
			skew := time.Since(time.Unix(tsSec, 0))
			if skew < 0 {
				skew = -skew
			}
			if skew > h.maxTimestampSkew {
				http.Error(w, ErrStaleTimestamp.Error(), http.StatusUnauthorized)
				return
			}
		}
	}

	body, err := VerifyRequest(w, r, h.pubKey, h.maxBodyBytes)
	if err != nil {
		switch {
		case errors.Is(err, ErrBodyTooLarge):
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, ErrMissingSignature), errors.Is(err, ErrInvalidSignature):
			http.Error(w, "invalid request signature", http.StatusUnauthorized)
		default:
			http.Error(w, "bad request", http.StatusBadRequest)
		}
		return
	}

	var inter types.InteractionData
	if err := jsonv2.Unmarshal(body, &inter); err != nil {
		http.Error(w, "invalid interaction json", http.StatusBadRequest)
		return
	}

	if inter.Type == types.InteractionTypePing {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":1}`))
		return
	}

	resp := &WebhookResponder{w: w}
	dispatchErr := h.dispatch(r.Context(), inter, resp)
	written := resp.closeWindow()

	if dispatchErr != nil {
		h.logger.Error("webhook dispatch failed", "interaction_id", inter.ID, "err", dispatchErr)
		if h.onError != nil {
			h.onError(r, dispatchErr)
		}
		if !written {
			http.Error(w, "internal interaction error", http.StatusInternalServerError)
		}
		return
	}

	if !written {
		w.WriteHeader(http.StatusAccepted)
	}
}
