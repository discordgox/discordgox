# Examples

Runnable programs covering the main packages in `github.com/discordgox/discordgox`. All examples live inside the root Go module, build with `CGO_ENABLED=0`, and require Go 1.27 or newer.

| Example | Focus | Environment Variables |
| :--- | :--- | :--- |
| [ping_pong](ping_pong/main.go) | Gateway events, intents, message replies, signal shutdown | `DISCORD_TOKEN` |
| [slash_commands](slash_commands/main.go) | `Router`, subcommands, autocomplete, context menus, cooldowns, permissions, `SmartSync` | `DISCORD_TOKEN`, `GUILD_ID` (optional) |
| [components_and_modals](components_and_modals/main.go) | Action rows, buttons, select menus, Components v2 containers, modals, parametric routes | `DISCORD_TOKEN`, `GUILD_ID` (optional) |
| [collectors](collectors/main.go) | Ad-hoc `AwaitComponent` prompts and `CollectMessages` streams via `iter.Seq` | `DISCORD_TOKEN`, `GUILD_ID` (optional) |
| [rest_and_pagination](rest_and_pagination/main.go) | Standalone `rest.Client`, `iter.Seq2` pagination, embeds, file uploads, `APIError` checks | `DISCORD_TOKEN`, `CHANNEL_ID`, `SEND_SAMPLE` (optional) |
| [webhook_interactions](webhook_interactions/main.go) | HTTP-only Ed25519 interactions server via `Client.WebhookHandler` | `DISCORD_PUBLIC_KEY`, `DISCORD_TOKEN` (optional), `DISCORD_APP_ID` (optional), `ADDR` (optional) |
| [cache_and_submanagers](cache_and_submanagers/main.go) | `WithSafeClones`, cache `Sweeper`, `metrics.Funcs`, presence, live sub-managers, `Before`/`After` snapshots | `DISCORD_TOKEN` |
| [sharding](sharding/main.go) | Multi-shard Gateway setup, `zstd-stream` compression, `SessionStore`, ordered channel workers, `CloseResumable` | `DISCORD_TOKEN`, `SHARD_COUNT` (optional), `SHARD_IDS` (optional) |
| [oauth2](oauth2/main.go) | Discord OAuth2 login/callback `net/http` handlers, PKCE S256, `MemoryTokenStore`, single-flight `TokenFor`, `UserClient` | `DISCORD_CLIENT_ID`, `DISCORD_REDIRECT_URI`, `DISCORD_CLIENT_SECRET` (optional for PKCE) |

## Running an example

Pass `GUILD_ID` when running interaction examples so commands sync to a test server right away instead of waiting up to an hour for global command propagation.

```bash
DISCORD_TOKEN=your_bot_token go run ./_examples/ping_pong
```

```bash
DISCORD_TOKEN=your_bot_token GUILD_ID=your_guild_id go run ./_examples/slash_commands
```

Verify that all examples compile cleanly with pure Go (`...` wildcards skip underscore-prefixed directories, so each directory is checked directly):

```bash
for dir in _examples/*/; do
  CGO_ENABLED=0 go vet "./${dir%/}"
  CGO_ENABLED=0 go build -o /dev/null "./${dir%/}"
done
```
