# Gateway and Events

Gateway dispatch events arrive on each shard WebSocket, update `Client.State` (unless disabled via `WithReadOnlyCache(true)`), and invoke typed subscribers registered via `discord.On`, `discord.Once`, or `client.On*` convenience helpers.

## Subscribing to Events

`discord.On` registers a persistent listener and returns an unsubscribe function. `discord.Once` runs the handler at most once and unregisters it automatically.

```go
unsub := discord.On(client, func(ev *discord.MessageCreateEvent) {
	if ev.Message.Author() == nil || ev.Message.Author().Bot() {
		return
	}
	if ev.Message.Content() == "!ping" {
		_, _ = ev.Message.ReplyContent(context.Background(), "pong")
	}
})
defer unsub()
```

Convenience helpers also exist directly on `Client`, such as `client.OnReady`, `client.OnMessageCreate`, `client.OnInteractionCreate`, `client.OnGuildCreate`, and the full Discord v10 set in `events_v10.go`. Calling `client.Router()` registers an internal `OnInteractionCreate` listener automatically.

For raw Gateway frames, subscribe to `*discord.RawDispatchEvent`:

```go
discord.On(client, func(ev *discord.RawDispatchEvent) {
	// ev.ShardID, ev.Type, ev.Data (jsontext.Value)
})
```

## Before and After State Snapshots

Mutation and deletion events capture the previous cached state synchronously before `StateCache.ApplyGatewayEvent` updates the stores:

| Event | Before Snapshot | After State |
| :--- | :--- | :--- |
| `*GuildUpdateEvent` | `ev.Before *Guild` | `ev.After *Guild` |
| `*ChannelUpdateEvent` | `ev.Before *Channel` | `ev.After *Channel` |
| `*MemberUpdateEvent` | `ev.Before *Member` | `ev.After *Member` |
| `*MessageUpdateEvent` | `ev.Before *Message` | `ev.After *Message` |
| `*RoleUpdateEvent` | `ev.Before *types.RoleData` | `ev.After types.RoleData` |
| `*VoiceStateUpdateEvent` | `ev.Before *types.VoiceStateData` | `ev.After types.VoiceStateData` |
| `*PresenceUpdateEvent` | `ev.Before *types.PresenceUpdateData` | `ev.After types.PresenceUpdateData` |

`ev.Before` is `nil` if the entity was not in `Client.State` when the event arrived.

## Partials

If an event references an entity that is not in `Client.State` (for example `MESSAGE_DELETE`, `MESSAGE_UPDATE` without author, or `GUILD_MEMBER_REMOVE`), events are suppressed by default unless the matching partial flag is enabled:

```go
client, err := discord.New(
	token,
	discord.WithIntents(bitfield.IntentsNonPrivileged),
	discord.WithPartials(discord.PartialMessage|discord.PartialGuildMember|discord.PartialReaction),
)
```

Check `entity.IsPartial()` or whether `ev.Message` is populated before reading fields that Discord omits from delete payloads.

## Execution Model, Ordering, and Panics

- By default (`WithSyncEvents(false)`), each event handler runs in its own goroutine with panic recovery so handlers blocking on `AwaitMessage` or `AwaitComponent` never stall the shard reader loop.
- When channel ordering matters, enable `WithOrderedChannelEvents(workers)`:
  - `WithOrderedChannelQueueSize(size)` sets the per-worker channel buffer (default 256).
  - `WithOrderedChannelOverflow(policy)` selects what happens when a worker queue fills: `OrderedOverflowAsync` (default), `OrderedOverflowDrop`, or `OrderedOverflowBlock`.
- `WithSyncEvents(true)` runs listeners inline on the reader goroutine (useful in deterministic unit tests, but never block on collectors inside sync handlers).
- `WithPanicHandler(fn)` receives `(event, recoveredValue, stackTrace)` whenever an event listener panics.

## Presence Updates (Opcode 3)

Set initial presence before `IDENTIFY` or update presence live across all shards (or a single shard):

```go
client, err := discord.New(
	token,
	discord.WithPresence(
		builders.NewPresence().
			SetStatus(types.PresenceStatusOnline).
			AddActivities(builders.NewWatchingActivity("events")).
			Build(),
	),
)

// Live update across all shards:
_ = client.SetActivity(ctx, types.PresenceStatusIdle, builders.NewPlayingActivity("Go 1.27").Build())
```

## Member Chunking (Opcode 8)

Request guild members over Gateway WebSocket and reassemble all `GUILD_MEMBERS_CHUNK` frames:

```go
res, err := client.RequestGuildMembers(ctx, guildID, discord.MemberChunkRequest{
	Query:     "",
	Limit:     0,
	Presences: true,
})
// res.Members, res.NotFound, res.Presences, res.ChunksReceived
```

Empty `Query` with `UserIDs == nil` serializes `"query":""` to request the full member list (requires `bitfield.IntentGuildMembers`).
