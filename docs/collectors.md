# Collectors

`collectors` provides type-safe, context-aware event awaiters and streams built on Go channels and `iter.Seq`. Built-in helpers exist on `Channel` and `Message`, and `collectors.New` / `collectors.Await` work with any custom event source.

## Single-Item Awaiters

`AwaitMessage`, `AwaitComponent`, and `AwaitReaction` wait for the first event accepted by `Filter`, or fail with `collectors.ErrTimeout` (`context.DeadlineExceeded`), `collectors.ErrIdleTimeout`, or `collectors.ErrStopped`.

```go
ev, err := channel.AwaitMessage(ctx, collectors.Options[*discord.MessageCreateEvent]{
	Timeout: 15 * time.Second,
	Filter: func(e *discord.MessageCreateEvent) bool {
		return e.Message.Author() != nil && e.Message.Author().ID() == authorID
	},
})
if errors.Is(err, collectors.ErrTimeout) {
	// Timed out before a matching message arrived.
}
```

### All Built-in Helpers

| Method | Event Type |
| :--- | :--- |
| `channel.AwaitMessage(ctx, opts)` | `*discord.MessageCreateEvent` |
| `channel.CollectMessages(ctx, opts)` | `*collectors.Collector[*discord.MessageCreateEvent]` |
| `channel.AwaitComponent(ctx, opts)` | `*discord.Interaction` |
| `channel.CollectComponents(ctx, opts)` | `*collectors.Collector[*discord.Interaction]` |
| `message.AwaitComponent(ctx, opts)` | `*discord.Interaction` |
| `message.CollectComponents(ctx, opts)` | `*collectors.Collector[*discord.Interaction]` |
| `message.AwaitReaction(ctx, opts)` | `*discord.ReactionAddEvent` |
| `message.CollectReactions(ctx, opts)` | `*collectors.Collector[*discord.ReactionAddEvent]` |

Note on `AwaitComponent` and `WithSyncEvents`: Keep `WithSyncEvents(false)` (the default) when calling `Await*` from inside an interaction or message handler. Calling `AwaitComponent` inside a synchronous handler blocks the shard reader goroutine and prevents future Gateway events from arriving.

## Streaming Collectors with `iter.Seq`

`CollectMessages`, `CollectComponents`, and `CollectReactions` return `*collectors.Collector[T]`, which implements `All()` returning `iter.Seq[T]`:

```go
col := message.CollectComponents(ctx, collectors.Options[*discord.Interaction]{
	Max:         5,
	Timeout:     60 * time.Second,
	IdleTimeout: 15 * time.Second,
	Filter: func(inter *discord.Interaction) bool {
		return inter.User() != nil && inter.User().ID() == ownerID
	},
})
defer col.Stop()

for inter := range col.All() {
	_, _ = inter.ReplyContent(ctx, "Clicked: "+inter.CustomID(), true)
}

fmt.Println("collector stopped:", col.EndReason()) // EndReasonMax, EndReasonTimeout, EndReasonIdleTimeout, EndReasonContext, EndReasonStopped
```

Breaking out of `for x := range col.All()` stops the collector automatically with `collectors.EndReasonStopped` and invokes its `unsubscribe` cleanup callback.

## Custom Collectors (for example Modals)

Use `collectors.New` or `collectors.Await` with `discord.On` for any custom event stream:

```go
modalSubmits, err := collectors.Await(
	ctx,
	collectors.Options[*discord.InteractionCreateEvent]{
		Max:     1,
		Timeout: 60 * time.Second,
		Filter: func(ev *discord.InteractionCreateEvent) bool {
			return ev.Interaction.Type() == types.InteractionTypeModalSubmit &&
				ev.Interaction.CustomID() == "ticket:form"
		},
	},
	func(push func(*discord.InteractionCreateEvent) bool) func() {
		return discord.On(client, func(ev *discord.InteractionCreateEvent) {
			push(ev)
		})
	},
)
```

## Stop Reasons and Errors

| Option / Behavior | Result |
| :--- | :--- |
| `Filter(item)` returns `false` | Item is ignored; does not increment `Max` count or reset `IdleTimeout`. |
| `Max` reached | `col.EndReason() == collectors.EndReasonMax`; `Await` returns `nil` error. |
| `Timeout` elapsed | `col.EndReason() == collectors.EndReasonTimeout`; `Await` returns `collectors.ErrTimeout` (`context.DeadlineExceeded`). |
| `IdleTimeout` elapsed | `col.EndReason() == collectors.EndReasonIdleTimeout`; `Await` returns `collectors.ErrIdleTimeout`. |
| Parent `ctx` canceled | `col.EndReason() == collectors.EndReasonContext`; `Await` returns `ctx.Err()`. |
| `Stop()` called or `All()` breaks early | `col.EndReason() == collectors.EndReasonStopped`; `Await` returns `collectors.ErrStopped`. |
