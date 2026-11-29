# `discord.go` Workspace Rules (`AGENTS.md`)

These rules apply across the entire `github.com/discordgox/discordgox` repository.

## 1. Architectural Invariants & Package DAG

Maintain a strict **zero-circular-dependency** hierarchy across all packages:

- **Layer 0 (Foundation)**: `snowflake`, `option`, `bitfield`, `formatters`, `collectors`, `metrics`
- **Layer 1 (Domain Models & Rules)**: `types`, `permissions`
- **Layer 2 (Transport, Storage & Builders)**: `rest`, `builders`, `cache`, `router`, `voice`
- **Layer 3 (Real-Time Sharding)**: `gateway`
- **Layer 4 (Porcelain Orchestrator)**: Root `package discord`

**Hard Constraints:**
1. Subpackages (`types`, `rest`, `gateway`, `cache`, `builders`, `router`, `voice`, `metrics`, etc.) must **never** import the root `discord` package.
2. The core module (`go.mod`) must remain **100% pure Go (`CGO_ENABLED=0`)** with minimal external dependencies (`github.com/coder/websocket` and `github.com/klauspost/compress`). Heavy or optional integrations (`wazero` DAVE MLS, `go-redis`, distributed brokers, HTTP proxy, OAuth2) belong in dedicated sub-modules (`voice/dave`, `contrib/redis`, `proxy`, `brokers`, `oauth2`).

## 2. Go 1.27+ & JSON v1 / v2 Dual Compatibility

- Use `encoding/json/v2` and `encoding/json/jsontext` internally for high-throughput serialization and streaming.
- Use `omitzero` struct tags alongside `option.Optional[T]` (2-state: omitted vs value) and `option.Nullable[T]` (3-state `PATCH`: `Undefined` omitted, `Null` -> `null`, `Value(v)` -> `v`).
- **Never** use raw primitive pointers (`*string`, `*int`, `*bool`) for Discord API payload fields; `option.Some(0)` and `option.Some(false)` must serialize their zero values (e.g. pure black embed color `0x000000`).
- Every custom JSON codec (`snowflake.ID`, `option.Optional[T]`, `option.Nullable[T]`, `bitfield.Permissions`, `types.AnyComponent`) must implement **both** `encoding/json/v2` (`MarshalJSONTo` / `UnmarshalJSONFrom`) and stdlib `encoding/json` v1 (`MarshalJSON` / `UnmarshalJSON`) so downstream callers using either JSON engine experience zero friction.

## 3. REST, Gateway, Cache & Sub-Manager Conventions

- **REST Rate Limiting (`rest/routes.go`)**:
  - Always normalize dynamic path parameters in `ParseRoute` (`:id` for numeric snowflakes, `:token` for webhook/interaction tokens, `:reaction` after `/reactions/`, `:code` after `/invites/` and `/guilds/templates/`) so dynamic URLs never leak unbounded rate-limit buckets.
  - Keep `channels`, `guilds`, and `webhooks` (including webhook token) isolated as `MajorParam`.
  - All REST methods must take `ctx context.Context` as their first parameter and accept variadic `...RequestOption` (`WithReason`, `WithQuery`, `WithHeader`, `WithCustomAuth`).
- **Snapshot vs. Live Cache Contract**:
  - Rich wrapper structs (`*discord.Guild`, `*discord.Channel`, `*discord.Member`, `*discord.Message`) embed an immutable event-time snapshot (`Data`).
  - Sub-managers (`guild.Members()`, `guild.Roles()`, `channel.Threads()`, etc.) must be **zero-allocation value handles** (`struct { client *Client; guildID Snowflake }`) whose `.Cache(...)` methods read live state from `client.State`.
- **Error Ergonomics (`types/errors.go`)**:
  - `types.APIError.Code` uses typed `types.ErrorCode` supporting `errors.Is(err, types.ErrCodeMissingPermissions)` as well as `FlattenErrors()` for nested Discord form validation trees.

## 4. Reference Repositories (`_refs/`) & Licensing

- `_refs/discordgo`, `_refs/discord.js`, `_refs/arikawa`, and `_refs/disgo` are local read-only reference repositories (ignored by `.gitignore`).
- **Never** edit, format, or commit files inside `_refs/`.
- When adapting constant tables or algorithms from reference libraries (BSD-3-Clause, Apache-2.0, ISC), preserve attribution in `THIRD_PARTY_NOTICES.md`.

## 5. Mandatory Verification Gate

Before concluding any phase or milestone:
1. Run `CGO_ENABLED=0 go vet ./...` (must exit `0`).
2. Run `go test -count=1 -race ./...` (all packages must pass with the race detector enabled).
