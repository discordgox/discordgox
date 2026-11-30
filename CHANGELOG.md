# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Runnable examples under `_examples/` covering Gateway events, slash commands, Components v2 and modals, collectors, standalone REST pagination, HTTP Ed25519 webhooks, cache configuration and live sub-managers, and sharding.
- CI build and vet checks for all `_examples/*` packages and `TestPackageLayeringDAG` in `internal/specdiff`.
- Initial `CHANGELOG.md`.

### Changed

- Aligned `discord.Version`, `rest.DefaultUserAgent`, Gateway `IdentifyProperties`, and documentation headers with `discordgox` `v0.1.0`.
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
