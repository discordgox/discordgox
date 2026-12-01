# discordgox Documentation

Reference guides for `github.com/discordgox/discordgox` targeting Go 1.27+ and Discord API v10.

## Guides

| Topic | Contents |
| :--- | :--- |
| [Getting Started](getting-started.md) | Installation, Go 1.27 requirement, intents, `Client` options, clean shutdown |
| [Gateway and Events](gateway-and-events.md) | Typed `On` / `Once` subscriptions, `Before`/`After` snapshots, partials, ordered workers, Op 3 presence, Op 8 chunking |
| [Slash Commands and Routing](slash-commands-and-routing.md) | `Router`, slash/subcommands, context menus, autocomplete, middlewares, `Sync`/`SmartSync`, Ed25519 HTTP webhooks |
| [Components and Modals](components-and-modals.md) | Buttons, select menus, Components v2 containers/sections, parametric custom IDs, modals |
| [Collectors](collectors.md) | `AwaitMessage`, `AwaitComponent`, `AwaitReaction`, `Collect*` streams, `collectors.New` / `collectors.Await` |
| [REST and Pagination](rest-and-pagination.md) | Standalone `rest.Client`, dynamic rate limits, `RequestOption`, streaming uploads, `iter.Seq2` paginators, `APIError` |
| [Cache and Sub-Managers](cache-and-submanagers.md) | 32-shard `MemoryStore`, `ScopedStore`, `WithSafeClones`, `Sweeper`, snapshot structs vs live sub-manager handles |
| [Permissions and Formatters](permissions-and-formatters.md) | `bitfield.Permissions`, base/channel permission calculation, thread inheritance, timeouts, mentions, timestamps, escapers |
| [Sharding, Voice, and Observability](sharding-voice-and-observability.md) | Multi-shard `Manager`, `SessionStore`, `IdentifyThrottler`, `CloseResumable`, `HandleRawDispatch`, Voice v8 & DAVE status, `metrics.Recorder` |
| [OAuth2](oauth2.md) | `oauth2.Client`, PKCE (S256), CSRF `StateStore`, grants/revocation, single-flight `TokenStore`, `UserClient`, and `net/http` handlers |
| [Architecture and Production](architecture-and-production.md) | 5-layer package DAG, JSON v1/v2 compatibility, planned submodules, production readiness checklist |
