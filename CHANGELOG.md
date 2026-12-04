# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.3.1] - 2026-12-04

### Added

- `oauth2.StateCookieConfig`, `oauth2.DefaultStateCookieName`, and `oauth2.WithStateCookie` to customize the browser-bound CSRF cookie used by `LoginHandler` and `CallbackHandler` (#47, PR #54).
- Redacted `oauth2.Token.String()` and `oauth2.Token.LogValue()` (`slog.LogValuer`) implementations to prevent accidental plaintext token logging (#52, PR #55).

### Changed

- Tightened repository GoDoc comments and documentation prose across packages and `docs/` (`a6eed74`).
- Documented `context.WithoutCancel(parentCtx)` drain semantics on `gateway.ShardConfig.HandlerQueueSize` (#53, PR #57).
- Updated `SECURITY.md` supported version policy to `v0.3.x / main` and bumped `rest.Version` (and `discord.Version` / `DefaultUserAgent`) to `0.3.1`.

### Fixed

- **OAuth2 HTTP (`oauth2/http.go`):** Bound OAuth2 `state` to an `HttpOnly; SameSite=Lax` browser cookie (`SHA-256` digest verified in constant time) to prevent Login CSRF, cleared the cookie after verified callbacks, and set `Allow: GET` on HTTP `405 Method Not Allowed` responses (#47, PR #54).
- **OAuth2 Concurrency & Hygiene (`oauth2/bearer.go`, `oauth2/store.go`):** Added single-flight refresh deduplication to `UserClient.Refresh` and `UserClient.EnsureFresh` (#49, PR #55), prevented `Client.TokenFor` from resurrecting deleted tokens or clobbering replaced tokens before and during HTTP refreshes (#50, PR #55), and normalized `"Bearer "` / `"Bot "` prefixes case-insensitively per RFC 9110 (#52, PR #55).
- **Voice Lifecycle & Reliability (`voice/connection.go`):** Handled the `Suspend()` vs `runSession()` empty-endpoint race without terminating the connection with `fatalErr` (#48, PR #56), and closed the Voice WebSocket on heartbeat write errors to prevent stalled `ws.Read` loops (#51, PR #56).

## [0.3.0] - 2026-12-03

### Added

- Zero-dependency `oauth2` package (`CGO_ENABLED=0`) supporting Discord API v10 Authorization Code + PKCE (`S256`), CSRF state helpers, token exchange/refresh/revocation, Client Credentials, Webhook & Bot install URL builders, and typed User/Guild/Connection endpoints (`_examples/oauth2/` included).
- `discord.WithGatewayHandlerQueueSize` `ClientOption` to configure `gateway.ManagerConfig.HandlerQueueSize`.
- `permissions.ComputeThreadPermissions` evaluating `PermissionSendMessagesInThreads` for implicit send-dependent permission stripping in threads (used automatically by `Channel.PermissionsForMember`).
- `types.InteractionData.Entitlements` and `types.InteractionData.AttachmentSizeLimit` with `omitzero` tags, plus nil-safe `RoleTags` null-presence helpers (`IsPremiumSubscriber`, `IsAvailableForPurchase`, `IsGuildConnections`).
- `voice.Connection.Suspend` for clean suspension when Discord emits `endpoint: null` during voice server reallocation.

### Changed

- Changed `types.ActivityParty.Size` from `[2]int` to `[]int` (`json:"size,omitzero"`) so `encoding/json/v2` cleanly decodes `[]`, `[1]`, and `[1, 4]` Rich Presence arrays, with deep slice cloning in `cache.ClonePresence`.
- Delegated `builders.RoleBuilder.SetHexColor` to `formatters.ParseHexColor`, rejecting signed hex strings while supporting `#`, `0x`, and bare 6-digit hex formats.
- Bumped `rest.Version` (and `discord.Version` / `DefaultUserAgent`) to `0.3.0`.

### Fixed

- **Router:** Prevented `time.Since` `math.MinInt64` overflow bypass on far-future `X-Signature-Timestamp` headers, trimmed signatures once in `VerifyRequest`, and replaced duplicate dynamic patterns in place in `Matcher.Add`.
- **Gateway:** Deferred `markReady()` until after `Handler` executes `READY`/`RESUMED` when `HandlerQueueSize > 0`, drained queued dispatches before flushing session state on reconnect, and re-read `Shard.Send` connection after `waitSendBudget`.
- **Voice:** Fixed same-guild voice channel moves, `ChannelID` filtering, `JoinVoice`/`LeaveVoice`/`Close` races, `endpoint: null` handling, `activateMedia` cancellation guards, UDP watcher shutdown waits, and DAVE `Reinit` sync.
- **Collectors:** Checked `ctx.Err()` before calling `subscribe` in `collectors.New` and unblocked `pumpEvents` when parent `ctx` is canceled.
- **Bitfield & Permissions:** Handled unknown/future permission bits in `Permissions.Missing` and `Permissions.Names` (closing `RequirePermissionsMiddleware` bypasses) and preserved send-dependent permissions in threads with `SendMessagesInThreads`.
- **Events:** Pruned fired `Once` handlers from snapshots immediately after emission and acquired `eventSem` before claiming `Once` under `OrderedOverflowDrop`.
- **REST:** Restored optimistic `b.remaining` on `429` with `X-RateLimit-Scope: shared`, aligned `X-RateLimit-Scope: global` detection in `Client.Do`, and reversed `PaginateGuildBans` pages in `Before` mode.
- **Cache & Structures:** Fixed `GUILD_DELETE` message sweep when `Channels` uses `NoopStore`, extended `GUILD_CREATE` reconnect reconciliation to channels/threads/voice states/stage instances/scheduled events/soundboard sounds, eliminated double miss metrics and `Set`/`Delete` ghost keys in `scopeIndexedStore`, normalized guilds in `FetchWithCounts`/`Guild.Edit`, and propagated `ctx` via `CacheCtx`.
- **Builders & Interactions:** Cloned `MessageReference` in `MessageBuilder.Build`, stopped mutating `MessageBuilder` flags on ephemeral `BuildInteractionReply`/`FollowUpBuilder`, enforced combined 6000-rune embed limit and legacy `ActionRow` rule, enforced implicit `max_values = 1` in `SelectMenuBuilder`/`FileUploadBuilder`, and restricted `LabelBuilder` children to modal input components.
- **Docs & CI:** Updated non-compiling `docs/` API snippets and `SECURITY.md` (`v0.2.x` / `main`), and deflaked `TestManagerMultiShardAndRouting` and `TestRouterGatewayCommandsComponentsModalsAndAwaitCoexistence`.

## [0.2.0] - 2026-12-01

### Breaking

- `voice.DAVEEngine` now also requires `Close() error`, `AddUser(userID)`, `RemoveUser(userID)`, and `AssignSSRCToCodec(ssrc, codec)`. Existing implementations must add these methods. `voice.Connection` calls them automatically (see `docs/sharding-voice-and-observability.md`).
- `rest.Client` no longer sets a fixed 15s `http.Client.Timeout`; it uses a 30s `ResponseHeaderTimeout` instead. Pass a custom `http.Client` via `rest.WithHTTPClient` to restore a hard overall timeout.
- `rest` retries transient network and `5xx` failures only for idempotent methods (`GET`, `HEAD`, `OPTIONS`, `PUT`, `DELETE`). Use `rest.WithRetryNonIdempotent(true)` to opt in for other methods. `429` retries are unchanged.
- `Router`'s `CooldownMiddleware` no longer clears every cooldown when it exceeds 100,000 keys; it evicts the oldest entries instead.

### Added

- `voice.DAVEBufferEngine` (optional `EncryptAudioTo` / `DecryptAudioTo`), `voice.DAVECodecOpus`, and `DAVECoordinator.EncryptTo` / `DecryptTo` for allocation-free media paths.
- `discord.CooldownMiddlewareWithOptions`, `CooldownStore`, and `WithCooldownKeyFunc` / `WithCooldownMaxKeys` / `WithCooldownStore` / `WithCooldownLogger`.
- `discord.WithMaxEventConcurrency` to bound asynchronous handler goroutines.
- `gateway.ShardConfig.HandlerQueueSize` and `gateway.ManagerConfig.HandlerQueueSize` for per-shard asynchronous handler dispatch.
- `cache.StateCache.ApplyMessageCreate`, `ApplyMessageDelete`, `ApplyGuildMemberAdd`, `ApplyGuildMemberUpdate`, `ApplyGuildMemberRemove`, and `ApplyVoiceStateUpdate`.
- `cache.EvictionHookable`, `cache.ScopedDeleter` (`DeleteByScope`), and a 32-shard scope index for guild/channel-scoped stores; context-aware `CacheCtx` / `LatestCtx` accessors on managers, structures, and sub-managers.
- `voice.Connection.UpdateServer`, `UpdateSession`, and `DAVECoordinator.SetChannelID` for voice server migration and channel moves.
- Runnable examples under `_examples/`, CI build/vet checks for all examples, `TestPackageLayeringDAG`, and this changelog.

### Fixed

- REST: shared-scope `429` responses no longer poison local buckets; reaction `DELETE` routes use separate buckets; idle global buckets are swept; `PaginateMessages` with `After` yields messages in chronological order.
- Gateway: IDENTIFY is throttled before dialing; `RESUME` is skipped when the stored `ShardCount` differs; failed `Manager.Start` can be retried; the send budget uses a sliding window; `Op 9` reconnects back off 1–5s; the compressed frame limit no longer blocks on a trailing read.
- Cache: partial `MESSAGE_UPDATE` for uncached messages no longer stores empty stubs, and `timestamp` / `type` are applied; `GuildData.Roles` / `Emojis` are no longer duplicated alongside the scoped stores and `GUILD_CREATE` removes roles and emojis deleted while offline; `MemoryStore.Set` applies `CloneFunc`; guild-scoped entities are indexed so `GUILD_DELETE` no longer scans every store.
- Voice: handlers for `VOICE_STATE_UPDATE` / `VOICE_SERVER_UPDATE` persist after `JoinVoice`; `JoinVoice` sends Op 4 `channel_id: null` on timeout; packets from unmapped SSRCs no longer trigger DAVE invalid-transition recovery; DAVE transition errors are logged; UDP read errors are logged and reconnect.
- Events: handler dispatch is lock-free, `Once` handlers fire exactly once under concurrency, and raw payloads are cloned only when a `RawDispatchEvent` listener exists.
- `discord.Version`, `rest.Version`, and the default User-Agent now share a single source.

### Changed

- Aligned `discord.Version`, `rest.DefaultUserAgent`, and Gateway `IdentifyProperties` with the release version.
- Fixed `README.md` Quick Start and `docs/` code snippets (`ReplyContent` return values, command registration via `Router.MustCommand`, and documented `OrderedChannelQueueSize` / `OrderedChannelOverflow` defaults).
- Filled in copyright attribution in `LICENSE` and updated CI specdiff/DAG verification to run `go test ./internal/specdiff` directly.

## [0.1.0] - 2026-11-29

### Added

- Pure-Go (`CGO_ENABLED=0`) Discord API v10 library for Go 1.27+ using `encoding/json/v2` internally while retaining `encoding/json` v1 codec compatibility.
- Layered package architecture: `snowflake`, `option`, `bitfield`, `formatters`, `collectors`, `metrics`, `types`, `permissions`, `rest`, `builders`, `cache`, `router`, `voice`, `gateway`, and root `discord`.
- Dynamic REST v10 client (`rest`) with bucket coalescing, global request budgeting, streaming multipart uploads, and `iter.Seq2` pagination.
- Multi-shard Gateway v10 client (`gateway`) with `zstd-stream` and `zlib-stream` decompression, `SessionStore`, and `IdentifyThrottler`.
- 32-shard LRU/TTL `MemoryStore` and `ScopedStore` secondary indexing (`cache`), immutable snapshots, and zero-allocation live sub-managers.
- Unified interaction router (`router` and `discord.Router`) with Ed25519 HTTP webhook verification, middlewares, and parametric custom ID matching.
- Voice Gateway v8 transport (`voice`) with `aead_aes256_gcm_rtpsize` framing and `DAVECoordinator` state machine.
