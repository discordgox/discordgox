# Slash Commands and Routing

`discord.Router` routes slash commands, subcommands, subcommand groups, context menus, autocomplete queries, message components, and modal submissions from both Gateway (`INTERACTION_CREATE`) and HTTP Webhooks.

## Command Definitions and Registration

Define commands with `builders.NewSlashCommand`, `builders.NewUserContextCommand`, or `builders.NewMessageContextCommand` and register them together with handlers using `r.Command` or `r.MustCommand`:

```go
r := client.Router()

weatherCmd := builders.NewSlashCommand("weather", "Check city weather").
	AddOptions(
		builders.StringOption("city", "City name").
			SetRequired(true).
			SetAutocomplete(true),
		builders.BooleanOption("ephemeral", "Only show to you"),
	)

r.MustCommand(weatherCmd, func(c *discord.InteractionContext) error {
	city := c.Options().StringValue("city")
	ephemeral := c.Options().BoolValue("ephemeral")
	_, err := c.ReplyContent(c.Context(), "Weather for "+city+": clear", ephemeral)
	return err
})
```

For subcommands and groups, register routes matching the command hierarchy:

```go
adminCmd := builders.NewSlashCommand("admin", "Server tools").
	AddSubcommandGroup(
		builders.NewSubcommandGroup("role", "Manage roles").
			AddSubcommand(
				builders.NewSubcommand("create", "Create a role").
					AddOptions(builders.StringOption("name", "Role name").SetRequired(true)),
			),
	).
	AddSubcommand(
		builders.NewSubcommand("audit", "Show recent audit logs"),
	)

_ = r.RegisterDefinitions(adminCmd)
r.Subcommand("admin", "audit", handleAudit)
r.SubcommandGroup("admin", "role", "create", handleRoleCreate)
```

### Autocomplete and Context Menus

```go
r.AutocompleteOption("weather", "city", func(c *discord.InteractionContext) error {
	_, focusedVal, _, _ := c.Options().Focused()
	return c.Autocomplete(c.Context(),
		types.ApplicationCommandOptionChoice{Name: focusedVal + " (TR)", Value: focusedVal},
	)
})

r.MustCommand(builders.NewUserContextCommand("User Info"), func(c *discord.InteractionContext) error {
	targetID, _ := c.TargetID()
	_, err := c.ReplyContent(c.Context(), "Target user ID: "+targetID.String(), true)
	return err
})
```

## Typed Option Resolution

`c.Options()` (or `interaction.Options()`) returns `*discord.OptionResolver`:

- Strings: `String(name)` -> `(string, bool)`, `StringValue(name)` -> `string`
- Integers / Floats / Bools: `Int(name)` (`(int64, bool)`), `Float(name)`, `Bool(name)` (and `*Value` zero-default variants)
- Discord objects (merged from `resolved` + `StateCache`): `User(name)`, `Member(name)`, `Role(name)`, `Channel(name)`, `Attachment(name)`
- Subcommands & focus: `Subcommand()`, `SubcommandGroup()`, `Focused()` -> `(optionName, stringValue, optionType, ok)`

## Sync vs. SmartSync

`r.Definitions()` exports registered `ApplicationCommandData` definitions in registration order:

- `r.SyncGlobal(ctx, appID)` / `r.SyncGuild(ctx, appID, guildID)` unconditionally calls bulk overwrite.
- `r.SmartSyncGlobal(ctx, appID)` / `r.SmartSyncGuild(ctx, appID, guildID)` fetches currently registered commands first and compares them semantically (normalizing option ordering, empty localization maps, and numeric choice types). It sends `PUT` bulk overwrite only when commands actually changed, saving rate limits on restarts.

Passing `appID == 0` uses `client.ApplicationID()`. Call sync inside `READY` for Gateway bots or pass a preset ID via `discord.WithApplicationID(id)` for standalone REST/webhook processes.

## Middlewares and Error Handling

`client.Router()` installs `discord.RecoverMiddleware(client.Logger)` by default so handler panics turn into errors rather than crashing the process.

```go
r.Use(discord.CooldownMiddleware(3 * time.Second))

r.Slash("ban", handleBan) // Add per-handler RequirePermissionsMiddleware inside or via dedicated sub-router
r.OnError(func(c *discord.InteractionContext, err error) {
	if errors.Is(err, discord.ErrCooldownActive) || errors.Is(err, discord.ErrMissingPermissions) {
		_, _ = c.ReplyContent(c.Context(), err.Error(), true)
		return
	}
	client.Logger.Error("interaction error", "err", err)
})
```

Available built-in middlewares:

- `discord.RecoverMiddleware(logger)`: recovers panics even when `*InteractionContext` is nil.
- `discord.RequirePermissionsMiddleware(required)`: checks `c.Data.Member.Permissions` first, then falls back to cached `member.Permissions(ctx)` (including timeout restrictions).
- `discord.CooldownMiddleware(d, keyFn...)`: per-key rate limiting with bounded periodic map cleanup. Defaults key to `<type>:<command>:<customID>:<userID>`.

## Responses, Follow-Ups, and Deferrals

`Interaction` (embedded in `*InteractionContext`) tracks acknowledgement state (`IsAcknowledged()`, `IsDeferred()`):

- `ReplyContent(ctx, text, ephemeral)` / `ReplyBuilder(ctx, b, ephemeral, withResponse)` / `Reply(ctx, ReplyOptions{...})`
- `DeferReply(ctx, ephemeral)` and `EditReplyBuilder(ctx, b)` / `EditReplyContent(ctx, text)` / `DeleteReply(ctx)`
- `DeferUpdate(ctx)` / `UpdateBuilder(ctx, b, withResponse)` (for components)
- `FollowUp(ctx, params, ephemeral)` / `FollowUpBuilder(ctx, b, ephemeral)`
- `ShowModal(ctx, modalBuilder)`
- `Autocomplete(ctx, choices...)`

## Ed25519 HTTP Interaction Webhooks

Serve interactions over HTTPS (for serverless deployments or stateless webhook endpoints) using the same `Router`:

```go
handler, err := client.WebhookHandler(
	os.Getenv("DISCORD_PUBLIC_KEY"),
	router.WithMaxTimestampSkew(5*time.Minute),
	router.WithMaxBodyBytes(4<<20),
)
if err != nil {
	panic(err)
}

mux := http.NewServeMux()
mux.Handle("/interactions", handler)
```

`router.WebhookHandler` checks method `POST`, validates timestamp skew and Ed25519 hex signature length before reading the request body, enforces a max body limit (default 4 MiB), verifies `X-Signature-Ed25519` over `timestamp + body`, responds directly to `PING` (`{"type":1}`), and bridges synchronous interaction responses directly in the HTTP response body (including multipart file uploads). Handlers that do not respond inline receive `202 Accepted`.
