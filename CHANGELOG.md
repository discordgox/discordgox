# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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
