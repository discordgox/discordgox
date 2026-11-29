# discord.go

`discord.go` (`github.com/discordgox/discordgox`) is a modular Go 1.27+ library for Discord API v10, Gateway v10, HTTP Ed25519 Interactions, and Voice Gateway v8. The core module is pure Go (`CGO_ENABLED=0`) with two external runtime dependencies: `github.com/coder/websocket` and `github.com/klauspost/compress`.

## Requirements

- Go 1.27 or newer (uses `encoding/json/v2`, `encoding/json/jsontext`, and `iter.Seq` / `iter.Seq2`).
- Pure Go builds (`CGO_ENABLED=0` works across the full core module).

## Quick Start

```go
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
)

func main() {
	client, err := discord.New(
		os.Getenv("DISCORD_TOKEN"),
		discord.WithIntents(bitfield.IntentsNonPrivileged),
	)
	if err != nil {
		panic(err)
	}

	r := client.Router()
	r.Slash("ping", func(c *discord.InteractionContext) error {
		return c.ReplyContent(c.Context(), "Pong.", true)
	})

	discord.Once(client, func(ev *discord.ReadyEvent) {
		_, _ = r.SmartSyncGlobal(context.Background(), ev.ApplicationID)
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil {
		panic(err)
	}
}
```

## Capabilities

- **Dual JSON v1 and v2 serialization**: Core payload types (`snowflake.ID`, `option.Optional[T]`, `option.Nullable[T]`, `bitfield.Permissions`, `types.AnyComponent`) implement both `encoding/json/v2` (`MarshalJSONTo`/`UnmarshalJSONFrom`) and stdlib `encoding/json` (`MarshalJSON`/`UnmarshalJSON`).
- **Two-state and three-state field encoding**: `option.Optional[T]` distinguishes omitted fields from present zero values (`0`, `false`). `option.Nullable[T]` separates `Undefined` (omitted), `Null` (`null`), and `Value(v)` for `PATCH` requests.
- **Dynamic REST rate limiting and pagination**: Per-route `X-RateLimit-Bucket` coalescing, per-auth global request budgeting (default 50 RPS), automatic retries on 429 and 5xx, bounded streaming multipart uploads, and `iter.Seq2` cursors via `Paginate*`.
- **Single-method REST and typed errors**: Requests accept `context.Context` and variadic `rest.RequestOption` values (`WithReason`, `WithQuery`, `WithHeader`, `WithCustomAuth`). API errors decode into `*types.APIError`, supporting `errors.Is(err, types.ErrCodeMissingPermissions)` and `FlattenErrors()`.
- **Sharded Gateway v10**: Supports `zstd-stream` and `zlib-stream` transport compression (64 MiB frame cap), monotonic heartbeat latency tracking, `SessionStore` resume handling, `IdentifyThrottler` concurrency bucketing, Op 3 presence updates, and Op 8 member chunking.
- **Sharded LRU/TTL cache and live sub-managers**: 32-shard `cache.MemoryStore` with per-entity size/TTL limits, optional `cache.WithSafeClones`, `cache.Sweeper`, immutable event snapshots (`Data`), and value-type sub-managers (`guild.Members()`, `guild.Roles()`, `channel.Messages()`) that read live state.
- **Unified Gateway and Webhook interaction routing**: `discord.Router` handles slash commands, subcommands, context menus, autocomplete, parametric components (`ticket:close:{id}` or `:id`), and modals over Gateway or an `http.Handler` backed by `router.WebhookHandler` with Ed25519 signature verification.
- **Opt-in observability**: `metrics.Recorder` (or `metrics.Funcs`) receives REST, Gateway, and Cache callbacks when attached via `WithMetrics`. No background stats collector runs unless configured.
- **Voice Gateway v8 framing**: Implements `aead_aes256_gcm_rtpsize` UDP transport, UDP IP discovery, and the `voice.DAVECoordinator` state machine. Note that live Discord voice servers require an external `voice.DAVEEngine` implementation for DAVE E2EE (`4017` enforcement).

## Documentation

Read the guides in [docs/README.md](docs/README.md):

1. [Getting Started](docs/getting-started.md)
2. [Gateway and Events](docs/gateway-and-events.md)
3. [Slash Commands and Routing](docs/slash-commands-and-routing.md)
4. [Components and Modals](docs/components-and-modals.md)
5. [Collectors](docs/collectors.md)
6. [REST and Pagination](docs/rest-and-pagination.md)
7. [Cache and Sub-Managers](docs/cache-and-submanagers.md)
8. [Permissions and Formatters](docs/permissions-and-formatters.md)
9. [Sharding, Voice, and Observability](docs/sharding-voice-and-observability.md)
10. [Architecture and Production Readiness](docs/architecture-and-production.md)

A standalone integration and stress bot using only Go stdlib and this library is available in [testbot/README.md](testbot/README.md).
