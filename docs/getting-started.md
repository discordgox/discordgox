# Getting Started

This guide covers installing `discord.go`, choosing Gateway intents, configuring `discord.Client`, and handling shutdown signals.

## Installation

`discord.go` requires **Go 1.27 or newer** because it imports `encoding/json/v2`, `encoding/json/jsontext`, and `iter.Seq`/`iter.Seq2`.

```bash
go get github.com/discordgox/discordgox
```

## Choosing Intents

Import `github.com/discordgox/discordgox/bitfield` to pass Gateway intents when constructing a client:

```go
intents := bitfield.IntentsNonPrivileged |
	bitfield.IntentGuildMembers |
	bitfield.IntentMessageContent
```

Privileged intents (`bitfield.IntentGuildMembers`, `bitfield.IntentGuildPresences`, `bitfield.IntentMessageContent`) must also be enabled in the Discord Developer Portal. Connecting without portal approval causes Discord to close the WebSocket with code `4014` (`types.GatewayCloseDisallowedIntents`), wrapped as `*gateway.FatalGatewayError`.

## Client Initialization and Lifecycle

`discord.New` builds a `Client` without opening network connections. Choose one of two startup flows:

- `client.Start(ctx)` connects all shards and blocks until `ctx` cancels, a shard exits with a fatal error, or another goroutine calls `client.Close`. It then closes background sweepers, voice connections, shards, and worker pools.
- `client.Connect(ctx)` returns as soon as the initial shard handshakes finish. The caller must later invoke `client.Close(shutdownCtx)` or `client.CloseResumable(shutdownCtx)`.

```go
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/cache"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	client, err := discord.New(
		os.Getenv("DISCORD_TOKEN"),
		discord.WithIntents(bitfield.IntentsNonPrivileged),
		discord.WithLogger(logger),
		discord.WithCacheConfig(cache.WithSafeClones(cache.DefaultConfig())),
		discord.WithSweeper(cache.SweeperConfig{
			Interval:        2 * time.Minute,
			MessageLifetime: 15 * time.Minute,
		}),
	)
	if err != nil {
		panic(err)
	}

	discord.On(client, func(ev *discord.ReadyEvent) {
		logger.Info("connected",
			"user", ev.User.Username(),
			"application_id", ev.ApplicationID,
			"guilds", len(ev.Guilds),
		)
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := client.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("client exited with error", "err", err)
		os.Exit(1)
	}
}
```

## Common `ClientOption` Settings

| Option | Purpose |
| :--- | :--- |
| `WithIntents(intents)` | Sets Gateway Op 2 `IDENTIFY` intent bits. |
| `WithShardCount(n)` / `WithShardIDs(ids...)` | Overrides recommended `/gateway/bot` shard count or runs a subset of shard IDs. |
| `WithCompression(mode)` / `WithDisableCompression(bool)` | Configures `zstd-stream` (default) or `zlib-stream`. |
| `WithCacheConfig(cfg)` | Configures `StateCache` policies or custom `cache.Store` backends. |
| `WithSweeper(cfg)` | Runs periodic background cache eviction for TTL and aged messages. |
| `WithPartials(p)` | Emits events for uncached entities (`PartialMessage`, `PartialGuildMember`, `PartialsAll`). |
| `WithOrderedChannelEvents(workers)` | Routes channel-scoped events through a sharded FIFO worker pool. |
| `WithRESTOptions(opts...)` | Passes options such as `rest.WithMaxRetryAfter` or `rest.WithHTTPClient` to `Client.REST`. |
| `WithPanicHandler(fn)` | Receives recovered panics and stack traces from event handlers. |
| `WithApplicationID(id)` | Pre-populates `Client.ApplicationID()` before `READY` for REST/Webhook-only apps. |

Next: [Gateway and Events](gateway-and-events.md).
