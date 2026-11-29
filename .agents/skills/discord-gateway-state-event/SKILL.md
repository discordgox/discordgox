---
name: discord-gateway-state-event
description: >-
  Use this skill when adding or modifying Discord Gateway v10 opcodes (Op 3 Presence,
  Op 8 Member Chunking), dispatch events (`events*.go`), or `StateCache` entity
  synchronization (`cache/state.go`).
---

# Discord Gateway v10 Event & StateCache Workflow

Follow this procedure when adding or updating Gateway v10 opcodes, dispatch events, or state caching rules.

## 1. Define Raw Gateway Payload (`types/`)

1. Add or verify the raw dispatch payload struct in `types/` (e.g., `types/gateway.go` or domain-specific `types/*.go`).
2. Ensure `guild_id`, `channel_id`, and optional nested `member` / `user` fields match Discord's Gateway v10 payload specification (cross-check against `_refs/disgo/gateway` and `_refs/arikawa/v3/gateway`).

## 2. Update `StateCache.ApplyGatewayEvent` (`cache/state.go`)

1. Update `ApplyGatewayEvent(ctx context.Context, eventType string, raw jsontext.Value) error` in `cache/state.go`:
   - **Upserts (`*_CREATE`, `*_UPDATE`)**: Update the primary store (`Guilds`, `Channels`, `Members`, `Roles`, `Emojis`, `Messages`, `VoiceStates`, etc.) and any cascaded `Users` store entries.
   - **Outage Preservation (`GUILD_DELETE`)**: When `unavailable: true`, mark the cached guild unavailable instead of evicting its structural cache; only purge the guild and its scoped `CompositeKey` children when the bot was actually removed (`unavailable` is false/absent).
   - **Scoped Evictions (`*_DELETE`)**: Remove the entity using `CompositeKey{ScopeID: guildOrChannelID, EntityID: id}`.
2. If `metrics.Recorder` is configured on the store/cache, ensure hits, misses, and evictions are recorded without allocation overhead.

## 3. Add Typed Event & Porcelain Wrapper Hydration (`events*.go`)

1. Define the strongly-typed event struct in root `package discord` (e.g. `events.go` or `events_*.go`) embedding `BaseEvent` (`Client *Client`, `ShardID int`).
2. In `dispatchGatewayEvent`, unmarshal the raw `jsontext.Value` once and hydrate high-level wrappers (`*Guild`, `*Channel`, `*Member`, `*Message`, `*User`).
3. Respect `client.Partials`:
   - When an entity (such as an uncached message on `MESSAGE_DELETE` or `MESSAGE_REACTION_ADD`) is missing from `StateCache`, check whether the corresponding `Partial*` flag is enabled before emitting a partial wrapper with `IsPartial() == true`.
4. Ensure dispatch never blocks the shard read loop so handlers calling `AwaitComponent` or `AwaitMessage` cannot deadlock heartbeats.

## 4. Verification

1. Add a unit test feeding simulated Gateway JSON payloads into `StateCache.ApplyGatewayEvent` and `Client` event handlers (`On[EventType](client, ...)`).
2. Run:
   ```bash
   CGO_ENABLED=0 go vet ./cache/... ./gateway/... .
   go test -count=1 -race ./cache/... ./gateway/... .
   ```
