# REST and Pagination

Package `rest` (`github.com/discordgox/discord.go/rest`) can be used either through `client.REST` or as a standalone REST client (`rest.New`).

## Initialization and Options

```go
rc := rest.New(
	os.Getenv("DISCORD_TOKEN"),
	rest.WithMaxRetries(3),
	rest.WithMaxRetryAfter(60*time.Second),
	rest.WithRateLimitOffset(50*time.Millisecond),
	rest.WithGlobalRequestsPerSecond(50),
	rest.WithOnRateLimit(func(info rest.RateLimitInfo) {
		slog.Warn("rate limited", "route", info.BucketRoute, "global", info.Global, "wait", info.RetryAfter)
	}),
)
```

Other options:

- `WithHTTPClient(hc)`: replaces the default HTTP client (which clones `http.DefaultTransport` and strips `Authorization` and `Cookie` on cross-host redirects).
- `WithBaseURL`, `WithAPIVersion`, `WithAuthPrefix`, `WithUserAgent`, `WithCDN`.
- `WithRejectOnRateLimit(true)`: returns `*rest.RateLimitError` immediately instead of sleeping until reset.
- `WithDisableRateLimiter(true)`: disables client-side rate limiting when traffic goes through an external proxy.

## Rate Limiting and Buckets

`rest.RateLimiter` coordinates both per-route buckets and per-auth global budgets:

1. `ParseRoute` normalizes dynamic path segments (`:id`, `:token`, `:reaction`, `:code`) while keeping `channels`, `guilds`, and `webhooks` (hashed with the token) isolated as `MajorParam`.
2. Initial requests start in a default per-(auth, method, bucketRoute, majorParam) sequential queue. Once Discord returns `X-RateLimit-Bucket`, multiple routes sharing that server hash coalesce onto the same bucket.
3. Global 50 RPS budgets are tracked in `globalBuckets` keyed by `authPartition`, so multiple bot tokens or Bearer users sharing a single `rest.Client` never block each other.
4. Parsed `Retry-After` and `retry_after` floats are clamped to 24 hours to prevent signed overflow or multi-year sleeps, and waits longer than `maxRetryAfter` fail fast with `*rest.RateLimitError`.
5. Call `rc.Limiter().Sweep(15 * time.Minute)` periodically (started automatically by `discord.Client.Connect`) to evict idle route hashes and inactive buckets.

## Per-Request Options

All endpoint methods accept `ctx context.Context` first and variadic `...rest.RequestOption` last:

- `rest.WithReason("moderation cleanup")`: sets URL-escaped `X-Audit-Log-Reason`.
- `rest.WithHeader(key, value)` / `rest.WithQuery(key, value)`
- `rest.WithCustomAuth("Bearer", oauthToken)`: overrides authorization per call with its own isolated rate-limit partition.
- `rest.WithUnauthenticated()`: omits `Authorization` (for webhook or token exchange calls).

For `oauth2` token endpoints (`application/x-www-form-urlencoded`), `rest.Request.FormURLEncoded` encodes form parameters directly when non-empty.

## Streaming File Uploads

`rest.File` supports small buffers via `Reader` and large retryable streams via `io.ReadSeeker`:

```go
f, err := os.Open("clip.mp4")
if err != nil {
	return err
}
defer f.Close()

_, err = rc.CreateMessage(ctx, channelID, rest.CreateMessageParams{
	Content: option.Some("Attached video:"),
	Files: []rest.File{
		{Name: "clip.mp4", Reader: f},
	},
})
```

Files without a seeker below the buffer threshold are encoded in memory once. Files with `io.ReadSeeker` above the streaming threshold stream through an internal pipe initialized only after rate-limit acquisition, seeking back to the start on 429 or 5xx retries. Multipart `name` and `filename` fields escape quotes and CR/LF characters.

## `iter.Seq2` Paginators

Instead of manual cursor loops, range over `Paginate*` helpers using Go's `iter.Seq2`:

```go
for msg, err := range client.REST.PaginateMessages(ctx, channelID, rest.GetMessagesParams{Limit: option.Some(100)}) {
	if err != nil {
		return err
	}
	fmt.Println(msg.ID, msg.Content)
}
```

Available paginators in `rest/paginator.go`: `PaginateMessages`, `PaginateGuildMembers`, `PaginateGuildBans`, `PaginateAuditLog`, `PaginateReactions`, `PaginatePollAnswerVoters`, `PaginateScheduledEventUsers`, `PaginateEntitlements`, and `PaginateCurrentUserGuilds`. Breaking out of the `for` loop stops fetching further pages immediately.

## Typed Errors and Validation Trees

REST errors (4xx/5xx after retries) return `*types.APIError`. `APIError.Code` has type `types.ErrorCode`, which implements `error`:

```go
msg, err := client.REST.CreateMessage(ctx, channelID, params)
if errors.Is(err, types.ErrCodeMissingPermissions) {
	// Bot lacks SendMessages or ViewChannel in channelID.
}
var apiErr *types.APIError
if errors.As(err, &apiErr) {
	for _, fieldErr := range apiErr.FlattenErrors() {
		log.Println("validation error:", fieldErr)
	}
}
```

Error URLs redact webhook and interaction callback tokens before reaching `APIError.URL`, `RateLimitInfo.URL`, or wrapped HTTP client `*url.Error` messages.
