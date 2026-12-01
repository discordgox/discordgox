<div align="center">
	<p align="center">
		<picture>
			<source media="(prefers-color-scheme: dark)" srcset=".github/discordgox-dark.png">
			<source media="(prefers-color-scheme: light)" srcset=".github/discordgox-light.png">
			<img alt="DiscordGoX" src=".github/discordgox-light.png" width="700">
		</picture>
	</p>
	<p>
		<a href="https://discord.gg/luppux"><img src="https://img.shields.io/badge/join_us-on_discord-5865F2?logo=discord&logoColor=white" alt="Discord server" /></a>
		<a href="https://github.com/discordgox/discordgox/actions"><img src="https://github.com/discordgox/discordgox/actions/workflows/ci.yml/badge.svg" alt="CI status" /></a>
		<a href="https://pkg.go.dev/github.com/discordgox/discordgox"><img src="https://pkg.go.dev/badge/github.com/discordgox/discordgox.svg" alt="Go Reference" /></a>
	</p>
</div>

## About

[discordgox](https://pkg.go.dev/github.com/discordgox/discordgox) is a pure-Go (`CGO_ENABLED=0`) library for Go 1.27+ covering the [Discord API v10](https://discord.com/developers/docs/intro), Gateway v10, HTTP Ed25519 Interactions, and Voice Gateway v8. It uses `encoding/json/v2` internally while keeping stdlib `encoding/json` compatibility and ships with two external runtime dependencies: [coder/websocket](https://github.com/coder/websocket) and [klauspost/compress](https://github.com/klauspost/compress).

## Packages

All packages below live in the [discordgox](https://pkg.go.dev/github.com/discordgox/discordgox) Go module and can be imported together or standalone:

- [`discord`](.) (root package): top-level `Client`, event dispatcher, interaction `Router`, live sub-managers, and voice orchestration.
- [`rest`](rest): standalone Discord REST API v10 client, dynamic `X-RateLimit-Bucket` coalescing, streaming multipart uploads, and `iter.Seq2` paginators.
- [`gateway`](gateway): multi-shard Gateway v10 WebSocket manager, `zstd-stream`/`zlib-stream` compression, `SessionStore`, and `IdentifyThrottler`.
- [`oauth2`](oauth2): pure-Go Discord OAuth2 client, PKCE (S256), CSRF `StateStore`, single-flight `TokenStore`, Bearer helpers, and `net/http` handlers.
- [`cache`](cache): 32-shard LRU/TTL `MemoryStore`, `ScopedStore` secondary indexes, `WithSafeClones`, and `Sweeper`.
- [`builders`](builders): validated payload builders for embeds, messages, commands, components, Components v2, modals, polls, channels, roles, and AutoMod rules.
- [`router`](router): parametric custom ID matcher and `WebhookHandler` with Ed25519 request verification.
- [`voice`](voice): Voice Gateway v8 signaling, UDP IP discovery, `aead_aes256_gcm_rtpsize` RTP transport, and `DAVECoordinator`.
- [`collectors`](collectors): generic context-aware `Collector` and `Await` helpers over `iter.Seq`.
- [`types`](types), [`bitfield`](bitfield), [`permissions`](permissions), [`formatters`](formatters), [`snowflake`](snowflake), [`option`](option), [`metrics`](metrics): Discord v10 data models, permission math, markdown/escapers, snowflakes, 2-state/3-state optionals, and opt-in telemetry.

## Requirements

- Go 1.27 or newer (uses `encoding/json/v2`, `encoding/json/jsontext`, and `iter.Seq` / `iter.Seq2`).
- Pure Go builds (`CGO_ENABLED=0` works across the full core module).

## Installation

```bash
go get github.com/discordgox/discordgox
```

The Go module path is `github.com/discordgox/discordgox` and the root package name is `discord`.

## Quick Start

```go
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	discord "github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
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
	r.MustCommand(
		builders.NewSlashCommand("ping", "Reply with pong"),
		func(c *discord.InteractionContext) error {
			_, err := c.ReplyContent(c.Context(), "Pong.", true)
			return err
		},
	)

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

## Examples

Runnable examples for Gateway bots, slash commands, Components v2, modals, collectors, standalone REST pagination, Ed25519 HTTP webhooks, caching, sharding, and OAuth2 live in [`_examples/README.md`](_examples/README.md):

- [Ping Pong](_examples/ping_pong/main.go): basic Gateway events and message replies
- [Slash Commands](_examples/slash_commands/main.go): `Router`, subcommands, autocomplete, context menus, and `SmartSync`
- [Components and Modals](_examples/components_and_modals/main.go): buttons, select menus, Components v2, and modals
- [Collectors](_examples/collectors/main.go): `AwaitComponent` and `CollectMessages` streams
- [REST and Pagination](_examples/rest_and_pagination/main.go): standalone `rest.Client`, `PaginateMessages`, embeds, and file uploads
- [Webhook Interactions](_examples/webhook_interactions/main.go): HTTP Ed25519 webhook server
- [Cache and Sub-Managers](_examples/cache_and_submanagers/main.go): `WithSafeClones`, `Sweeper`, `metrics.Funcs`, and live sub-managers
- [Sharding](_examples/sharding/main.go): `zstd-stream` sharding, ordered workers, and `CloseResumable`
- [OAuth2](_examples/oauth2/main.go): `net/http` login/callback handlers, PKCE S256, `MemoryTokenStore`, and Bearer `UserClient`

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
10. [OAuth2](docs/oauth2.md)
11. [Architecture and Production Readiness](docs/architecture-and-production.md)

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md) before opening a pull request, and run `CGO_ENABLED=0 go vet ./...` and `go test -count=1 -race ./...`. See [docs/architecture-and-production.md](docs/architecture-and-production.md) for package layering and JSON compatibility rules.

## Help

For questions, bug reports, or help using `discordgox`, join the [Discord server](https://discord.gg/luppux) or [open an issue on GitHub](https://github.com/discordgox/discordgox/issues).
