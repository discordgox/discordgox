package rest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/types"
)

// Version is the semantic version of the discordgox module.
const Version = "0.3.1"

// DefaultUserAgent is the User-Agent header sent on REST requests unless overridden by WithUserAgent.
const DefaultUserAgent = "DiscordBot (https://github.com/discordgox/discordgox, " + Version + ")"

// CustomAuth overrides the Client's default token for a single REST request.
type CustomAuth struct {
	Prefix string
	Token  string
}

// Request describes a single Discord REST API call.
type Request struct {
	Route           Route
	Body            any
	FormFields      map[string]string
	FormURLEncoded  url.Values
	Files           []File
	Query           url.Values
	Headers         http.Header
	Reason          string
	Auth            *CustomAuth
	Unauthenticated bool
}

// RequestOption mutates a Request before execution.
type RequestOption func(*Request)

// WithReason attaches an X-Audit-Log-Reason header to the request.
func WithReason(reason string) RequestOption {
	return func(r *Request) { r.Reason = reason }
}

// WithHeader adds or sets a custom HTTP header on the request.
func WithHeader(key, value string) RequestOption {
	return func(r *Request) {
		if r.Headers == nil {
			r.Headers = make(http.Header)
		}
		r.Headers.Set(key, value)
	}
}

// WithQuery sets a URL query parameter on the request.
func WithQuery(key, value string) RequestOption {
	return func(r *Request) {
		if r.Query == nil {
			r.Query = make(url.Values)
		}
		r.Query.Set(key, value)
	}
}

// WithCustomAuth overrides the authorization token for a single request.
func WithCustomAuth(prefix, token string) RequestOption {
	return func(r *Request) {
		r.Auth = &CustomAuth{Prefix: prefix, Token: token}
	}
}

// WithUnauthenticated sends the request without an Authorization header (e.g. webhooks).
func WithUnauthenticated() RequestOption {
	return func(r *Request) {
		r.Unauthenticated = true
	}
}

// ClientOption configures a REST Client.
type ClientOption func(*Client)

// WithHTTPClient overrides the *http.Client used to execute REST requests.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Discord REST API base URL (trailing slashes are trimmed).
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		if baseURL != "" {
			c.baseURL = strings.TrimRight(baseURL, "/")
		}
	}
}

// WithAPIVersion sets the Discord REST API version path segment (for example, 10 for /v10).
func WithAPIVersion(version int) ClientOption {
	return func(c *Client) { c.apiVersion = version }
}

// WithAuthPrefix sets the Authorization header scheme prefix (defaults to "Bot").
func WithAuthPrefix(prefix string) ClientOption {
	return func(c *Client) {
		if prefix != "" {
			c.authPrefix = strings.TrimSpace(prefix)
		}
	}
}

// WithUserAgent overrides the User-Agent header sent on REST requests.
func WithUserAgent(ua string) ClientOption {
	return func(c *Client) {
		if ua != "" {
			c.userAgent = ua
		}
	}
}

// WithLogger sets the structured logger used for retry and rate-limit warnings.
func WithLogger(logger *slog.Logger) ClientOption {
	return func(c *Client) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithMaxRetries sets the maximum number of retry attempts on transient network errors, 429s, and 5xx responses.
func WithMaxRetries(maxRetries int) ClientOption {
	return func(c *Client) {
		if maxRetries >= 0 {
			c.maxRetries = maxRetries
		}
	}
}

// WithRateLimitOffset adds an extra duration buffer to rate-limit reset wait times.
func WithRateLimitOffset(offset time.Duration) ClientOption {
	return func(c *Client) {
		if offset >= 0 {
			c.offset = offset
		}
	}
}

// WithGlobalRequestsPerSecond sets the global per-second request budget for the client rate limiter.
func WithGlobalRequestsPerSecond(limit int) ClientOption {
	return func(c *Client) {
		if limit > 0 {
			c.globalRPS = limit
		}
	}
}

// WithRejectOnRateLimit configures the client to return *RateLimitError immediately instead of sleeping on rate limits.
func WithRejectOnRateLimit(reject bool) ClientOption {
	return func(c *Client) { c.rejectOnRateLimit = reject }
}

// WithOnRateLimit registers a callback invoked whenever a request is delayed or rejected by a rate limit.
func WithOnRateLimit(fn func(RateLimitInfo)) ClientOption {
	return func(c *Client) { c.onRateLimit = fn }
}

// WithCDN overrides the *CDN URL builder attached to Client.CDN.
func WithCDN(cdn *CDN) ClientOption {
	return func(c *Client) {
		if cdn != nil {
			c.CDN = cdn
		}
	}
}

// WithMetrics attaches a zero-dependency telemetry Recorder to the REST Client.
func WithMetrics(m metrics.Recorder) ClientOption {
	return func(c *Client) {
		c.metrics = m
	}
}

// DefaultMaxRetryAfter bounds how long Client.Do waits on HTTP 429 before returning *RateLimitError.
const DefaultMaxRetryAfter = 60 * time.Second

// WithMaxRetryAfter configures the maximum Retry-After wait tolerated before returning
// a *RateLimitError instead of blocking (negative values disable the cap).
func WithMaxRetryAfter(d time.Duration) ClientOption {
	return func(c *Client) {
		if d < 0 {
			c.maxRetryAfter = 0
		} else if d > 0 {
			c.maxRetryAfter = d
		}
	}
}

// WithDisableRateLimiter disables client-side rate limiting (for external REST proxies).
func WithDisableRateLimiter(disable bool) ClientOption {
	return func(c *Client) { c.disableRateLimiter = disable }
}

// WithRetryNonIdempotent allows retrying non-idempotent HTTP methods (such as POST
// and PATCH) on transient network errors and 5xx responses. Disabled by default to
// prevent duplicate side effects; 429 rate-limit retries always apply to all methods.
func WithRetryNonIdempotent(enabled bool) ClientOption {
	return func(c *Client) { c.retryNonIdempotent = enabled }
}

func isIdempotentMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

// Client is a standalone, concurrency-safe Discord REST API v10 client.
type Client struct {
	CDN *CDN

	token              string
	authPrefix         string
	baseURL            string
	apiVersion         int
	userAgent          string
	httpClient         *http.Client
	logger             *slog.Logger
	metrics            metrics.Recorder
	maxRetries         int
	maxRetryAfter      time.Duration
	offset             time.Duration
	globalRPS          int
	rejectOnRateLimit  bool
	retryNonIdempotent bool
	onRateLimit        func(RateLimitInfo)
	disableRateLimiter bool
	limiter            *RateLimiter
}

// New constructs a new REST Client. Any accidental leading "Bot " or "Bearer "
// prefix in token is normalized automatically. Callers should pass context deadlines
// to Client.Do / endpoint calls to bound total request and upload durations.
func New(token string, opts ...ClientOption) *Client {
	authPrefix := "Bot"
	cleanToken := strings.TrimSpace(token)
	switch {
	case strings.HasPrefix(cleanToken, "Bot "):
		cleanToken = strings.TrimSpace(strings.TrimPrefix(cleanToken, "Bot "))
		authPrefix = "Bot"
	case strings.HasPrefix(cleanToken, "Bearer "):
		cleanToken = strings.TrimSpace(strings.TrimPrefix(cleanToken, "Bearer "))
		authPrefix = "Bearer"
	}

	var transport http.RoundTripper
	if dt, ok := http.DefaultTransport.(*http.Transport); ok && dt != nil {
		cloned := dt.Clone()
		cloned.ResponseHeaderTimeout = 30 * time.Second
		transport = cloned
	}

	c := &Client{
		CDN:        DefaultCDN(),
		token:      cleanToken,
		authPrefix: authPrefix,
		baseURL:    DefaultAPIBaseURL,
		apiVersion: DefaultAPIVersion,
		userAgent:  DefaultUserAgent,
		httpClient: &http.Client{
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("rest: stopped after 10 redirects")
				}
				if len(via) > 0 && (!strings.EqualFold(req.URL.Host, via[0].URL.Host) || req.URL.Scheme != via[0].URL.Scheme) {
					req.Header.Del("Authorization")
					req.Header.Del("Cookie")
				}
				return nil
			},
		},
		logger:        slog.New(slog.DiscardHandler),
		maxRetries:    3,
		maxRetryAfter: DefaultMaxRetryAfter,
		offset:        50 * time.Millisecond,
		globalRPS:     50,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	if !c.disableRateLimiter {
		c.limiter = NewRateLimiter(c.globalRPS, c.offset)
		c.limiter.rejectOnRateLimit = c.rejectOnRateLimit
		c.limiter.onRateLimit = c.onRateLimit
		c.limiter.maxRetryAfter = c.maxRetryAfter
	}
	return c
}

// Limiter exposes the underlying dynamic RateLimiter (e.g. for periodic Sweep calls).
func (c *Client) Limiter() *RateLimiter {
	return c.limiter
}

// Do executes a Discord REST Request with rate limiting, retries, and context cancellation.
// Callers should bound total duration (especially for large uploads) using ctx.
func (c *Client) Do(ctx context.Context, req Request, out any, opts ...RequestOption) error {
	for _, opt := range opts {
		if opt != nil {
			opt(&req)
		}
	}

	var bodyBytes []byte
	var contentType string
	var err error
	useStreaming := len(req.Files) > 0 && filesUseStreaming(req.Files)

	if len(req.Files) > 0 || len(req.FormFields) > 0 {
		if !useStreaming {
			bodyBytes, contentType, err = encodeMultipart(req.Body, req.FormFields, req.Files)
			if err != nil {
				return err
			}
		}
	} else if len(req.FormURLEncoded) > 0 {
		bodyBytes = []byte(req.FormURLEncoded.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else if req.Body != nil {
		bodyBytes, err = jsonv2.Marshal(req.Body)
		if err != nil {
			return fmt.Errorf("rest: marshal request body: %w", err)
		}
		contentType = "application/json"
	}

	fullURL := c.buildURL(req.Route.Path, req.Query)
	safeURL := redactURL(fullURL)
	authHeader, authPartition := c.resolveAuth(req)

	for attempt := 0; ; attempt++ {
		var lease *Lease
		if c.limiter != nil {
			lease, err = c.limiter.Acquire(ctx, req.Route, authPartition, safeURL)
			if err != nil {
				return err
			}
		}

		var bodyReader io.Reader
		var streamRC io.ReadCloser
		attemptContentType := contentType
		if useStreaming {
			streamRC, attemptContentType, err = streamMultipart(req.Body, req.FormFields, req.Files)
			if err != nil {
				lease.Release(nil, 0, 0, false)
				return err
			}
			bodyReader = streamRC
		} else if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		}

		httpReq, err := http.NewRequestWithContext(ctx, req.Route.Method, fullURL, bodyReader)
		if err != nil {
			if streamRC != nil {
				_ = streamRC.Close()
			}
			lease.Release(nil, 0, 0, false)
			return fmt.Errorf("rest: build HTTP request: %w", redactError(err))
		}

		httpReq.Header.Set("User-Agent", c.userAgent)
		if authHeader != "" {
			httpReq.Header.Set("Authorization", authHeader)
		}
		if attemptContentType != "" && (useStreaming || len(bodyBytes) > 0) {
			httpReq.Header.Set("Content-Type", attemptContentType)
		}
		if req.Reason != "" {
			httpReq.Header.Set("X-Audit-Log-Reason", url.PathEscape(req.Reason))
		}
		for k, vals := range req.Headers {
			httpReq.Header.Del(k)
			for _, v := range vals {
				httpReq.Header.Add(k, v)
			}
		}

		attemptStart := time.Now()
		resp, err := c.httpClient.Do(httpReq)
		if streamRC != nil {
			_ = streamRC.Close()
		}
		if err != nil {
			err = redactError(err)
			lease.Release(nil, 0, 0, false)
			if c.metrics != nil {
				c.metrics.OnRESTRequest(req.Route.Method, req.Route.BucketRoute, 0, time.Since(attemptStart))
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if (c.retryNonIdempotent || isIdempotentMethod(req.Route.Method)) && attempt < c.maxRetries && isTransientNetError(err) {
				backoff := retryBackoff(attempt)
				c.logger.Warn("rest transient network error, retrying", "method", req.Route.Method, "route", req.Route.BucketRoute, "attempt", attempt+1, "err", err)
				if retryErr := prepareRetry(ctx, req.Files, useStreaming, backoff); retryErr != nil {
					return retryErr
				}
				continue
			}
			return fmt.Errorf("rest: %s %s: %w", req.Route.Method, req.Route.BucketRoute, err)
		}

		if c.metrics != nil {
			c.metrics.OnRESTRequest(req.Route.Method, req.Route.BucketRoute, resp.StatusCode, time.Since(attemptStart))
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lease.Release(resp.Header, resp.StatusCode, 0, false)
			return fmt.Errorf("rest: read response body: %w", readErr)
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			var rlPayload struct {
				RetryAfter float64 `json:"retry_after"`
				Global     bool    `json:"global"`
			}
			_ = jsonv2.Unmarshal(respBody, &rlPayload)

			retryAfter := clampRetryAfter(rlPayload.RetryAfter)
			if retryAfter <= 0 {
				retryAfter = parseSecondsHeader(resp.Header.Get("Retry-After"))
			}
			if retryAfter <= 0 {
				retryAfter = time.Second
			}

			isGlobal := rlPayload.Global || resp.Header.Get("X-RateLimit-Global") != "" || resp.Header.Get("X-RateLimit-Scope") == "global"
			lease.Release(resp.Header, resp.StatusCode, retryAfter, isGlobal)
			if c.metrics != nil {
				c.metrics.OnRESTRateLimit(req.Route.BucketRoute, isGlobal, retryAfter)
			}

			info := RateLimitInfo{
				Method:      req.Route.Method,
				URL:         safeURL,
				BucketRoute: req.Route.BucketRoute,
				MajorParam:  req.Route.MajorParam,
				RetryAfter:  retryAfter,
				Global:      isGlobal,
				Scope:       resp.Header.Get("X-RateLimit-Scope"),
			}
			if c.onRateLimit != nil {
				c.onRateLimit(info)
			}
			if c.rejectOnRateLimit || attempt >= c.maxRetries || (c.maxRetryAfter > 0 && retryAfter > c.maxRetryAfter) {
				return &RateLimitError{Info: info}
			}

			c.logger.Warn("rest 429 rate limited, retrying", "route", req.Route.BucketRoute, "global", isGlobal, "retry_after", retryAfter)
			if retryErr := prepareRetry(ctx, req.Files, useStreaming, retryAfter+c.offset); retryErr != nil {
				return retryErr
			}
			continue
		}

		lease.Release(resp.Header, resp.StatusCode, 0, false)

		if (c.retryNonIdempotent || isIdempotentMethod(req.Route.Method)) && isRetryableStatus(resp.StatusCode) && attempt < c.maxRetries {
			backoff := retryBackoff(attempt)
			c.logger.Warn("rest 5xx response, retrying", "status", resp.StatusCode, "route", req.Route.BucketRoute, "attempt", attempt+1)
			if retryErr := prepareRetry(ctx, req.Files, useStreaming, backoff); retryErr != nil {
				return retryErr
			}
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if resp.StatusCode == http.StatusNoContent || len(respBody) == 0 || out == nil {
				return nil
			}
			if err := jsonv2.Unmarshal(respBody, out); err != nil {
				return fmt.Errorf("rest: decode %s response: %w", req.Route.BucketRoute, err)
			}
			return nil
		}

		apiErr := &types.APIError{
			HTTPStatus: resp.StatusCode,
			Method:     req.Route.Method,
			URL:        safeURL,
		}
		if err := jsonv2.Unmarshal(respBody, apiErr); err != nil || apiErr.Message == "" {
			trimmed := strings.TrimSpace(string(respBody))
			if trimmed == "" {
				trimmed = resp.Status
			}
			apiErr.Message = trimmed
		}
		return apiErr
	}
}

func (c *Client) buildURL(path string, query url.Values) string {
	var b strings.Builder
	b.WriteString(c.baseURL)
	if c.apiVersion > 0 {
		b.WriteString("/v")
		b.WriteString(strconv.Itoa(c.apiVersion))
	}
	if !strings.HasPrefix(path, "/") {
		b.WriteByte('/')
	}
	b.WriteString(path)
	if len(query) > 0 {
		if strings.ContainsRune(path, '?') {
			b.WriteByte('&')
		} else {
			b.WriteByte('?')
		}
		b.WriteString(query.Encode())
	}
	return b.String()
}

func (c *Client) resolveAuth(req Request) (header, partition string) {
	if req.Unauthenticated {
		return "", "anon"
	}
	if req.Auth != nil {
		prefix := req.Auth.Prefix
		if prefix == "" {
			prefix = c.authPrefix
		}
		sum := sha256.Sum256([]byte(prefix + ":" + req.Auth.Token))
		return prefix + " " + req.Auth.Token, "custom:" + hex.EncodeToString(sum[:8])
	}
	if c.token == "" {
		return "", "anon"
	}
	return c.authPrefix + " " + c.token, "default"
}

func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isTransientNetError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "connection reset") || strings.Contains(msg, "EOF")
}

func retryBackoff(attempt int) time.Duration {
	d := 250 * time.Millisecond << attempt
	if d > 5*time.Second {
		return 5 * time.Second
	}
	return d
}

func redactError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.URL != "" {
		urlErr.URL = redactURL(urlErr.URL)
	}
	return err
}

func prepareRetry(ctx context.Context, files []File, useStreaming bool, wait time.Duration) error {
	if useStreaming {
		if err := rewindStreamingFiles(files); err != nil {
			return err
		}
	}
	return sleepContext(ctx, wait)
}
