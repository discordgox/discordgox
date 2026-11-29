# Cache and Sub-Managers

`cache.StateCache` separates storage policies from access handles: background writes come from Gateway events or REST fetches, event callbacks capture immutable snapshots (`Data`), and value-type sub-managers read live state on demand.

## Storage Configuration

Choose one of three built-in presets or customize per-entity `cache.EntityConfig`:

```go
// DefaultConfig: unlimited structural guild/channel/role/voice state,
// plus bounded LRU caches for Users (50k), Members (100k), Presences (50k), Messages (10k, 30m TTL).
cfg := cache.WithSafeClones(cache.DefaultConfig())

// MinimalConfig: disables high-volume Users, Members, Messages, and Presences.
cfgMinimal := cache.MinimalConfig()

// DisabledConfig: uses NoopStore for all 12 entity caches.
cfgDisabled := cache.DisabledConfig()
```

`cache.MemoryStore[K, V]` shards entries across 32 striped locks (power-of-two `ShardCount`; forced to 1 shard when `0 < MaxSize < 64` for exact small limits), supports O(1) LRU eviction, TTL expiration, and `Policy.RetainFilter`:

```go
cfg.Messages.Policy.RetainFilter = func(_ cache.CompositeKey, msg types.MessageData) bool {
	return msg.Pinned || !msg.WebhookID.IsSome()
}
```

### Safe Clones vs. Shared Slices

By default, `MemoryStore.Get` returns stored structs by value without cloning nested slices (fast zero-alloc cache reads). Enable `cache.WithSafeClones(cfg)` when callers might inspect or mutate nested slices (`Guild.Roles`, `Member.Roles`, `Message.Embeds`, `Channel.PermissionOverwrites`) safely across goroutines.

### Secondary Scope Indexes and `ScopedStore`

Channels, Members, Roles, Emojis, Messages, ScheduledEvents, and SoundboardSounds use secondary indexes (`ScopedStore`) keyed by parent `GuildID` or `ChannelID`, making `guild.Roles().CacheAll(ctx)` and `guild.Members().CacheAll(ctx)` `O(guild_entities)` rather than scanning every guild in memory.

- Evictions from `MemoryStore` (lazy TTL expiry in `Get`, LRU eviction in `Set`, `RetainFilter` rejection, and `Sweep`) notify `scopeIndexedStore` outside shard mutexes so secondary indexes never leak stale keys.
- External stores (for example a Redis backend module) can implement `cache.ScopedStore[K, V]` directly:

```go
type ScopedStore[K comparable, V any] interface {
	Store[K, V]
	GetByScope(ctx context.Context, scopeID snowflake.ID) ([]V, error)
}
```

When a custom `Store` implements `ScopedStore`, `StateCache` delegates `GuildRoles`, `GuildChannels`, `GuildMembers`, `GuildEmojis`, `GuildScheduledEvents`, `GuildSoundboardSounds`, and `ChannelMessages` directly to `GetByScope` without maintaining an in-memory map wrapper.

## `Sweeper`

Attach `discord.WithSweeper` to run periodic TTL and age-based eviction:

```go
discord.WithSweeper(cache.SweeperConfig{
	Interval:        2 * time.Minute,
	MessageLifetime: 15 * time.Minute,
	OnSweep: func(r cache.SweepReport) {
		slog.Debug("cache sweep", "total", r.Total, "messages", r.Messages)
	},
})
```

In addition, `StateCache.ApplyGatewayEvent` clears transient child slices (`Channels`, `Threads`, `Members`, `VoiceStates`, `Presences`, `StageInstances`, `GuildScheduledEvents`, `SoundboardSounds`) before saving `GuildData` into `StateCache.Guilds` so guild state does not duplicate entity stores, and sweeps channel messages on `CHANNEL_DELETE`, `THREAD_DELETE`, and permanent `GUILD_DELETE`.

## Snapshots vs. Live Sub-Managers

Wrapper structs (`*discord.Guild`, `*discord.Channel`, `*discord.Member`, `*discord.Message`, `*discord.User`) embed an immutable `Data` struct captured at event/fetch time. Call `.Latest()` to read the freshest cached snapshot from `client.State`:

```go
if latest, ok := guild.Latest(); ok {
	fmt.Println("Current name:", latest.Name())
}
```

Value-type sub-managers hold only `(client *Client, entityID Snowflake)` (`0 B/op` to construct) and read or write through `Client.State` and `Client.REST`:

```go
// Read cached members in O(guild_members):
members, err := guild.Members().CacheAll(ctx)

// Fetch a single member from REST and update StateCache:
member, err := guild.Members().Fetch(ctx, userID)

// Paginate channel messages with iter.Seq2:
for msg, err := range channel.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: option.Some(50)}) {
	if err != nil {
		return err
	}
	fmt.Println(msg.Content())
}
```

Available sub-managers:

- `guild`: `Members()`, `Roles()`, `Channels()`, `Threads()`, `Bans()`, `Emojis()`, `Stickers()`, `Webhooks()`, `Invites()`, `AutoMod()`, `ScheduledEvents()`, `Soundboard()`, `AuditLogs()`
- `channel`: `Messages()`, `Threads()`, `Overwrites()`, `Pins()`, `Webhooks()`, `Invites()`
- `member`: `Roles()`
- `message`: `Reactions()`
