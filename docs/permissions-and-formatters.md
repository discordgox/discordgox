# Permissions and Formatters

Packages `bitfield`, `permissions`, and `formatters` have zero network dependencies and handle Discord permission math, bitfields, colors, mentions, timestamps, and markdown escaping.

## Bitfields (`bitfield`)

`bitfield` provides typed `uint64` masks (`Permissions`, `Intents`, `MessageFlags`, `UserFlags`, `ChannelFlags`, `GuildSystemChannelFlags`) and generic helpers (`Has`, `Any`, `Add`, `Remove`):

```go
required := bitfield.PermissionSendMessages | bitfield.PermissionEmbedLinks

// Permissions.Has treats PermissionAdministrator as granting all permissions.
// Use Permissions.HasRaw to inspect the literal bit without Administrator elevation.
if memberPerms.Has(required) {
	// Allowed (or Administrator)
}

missing := memberPerms.Missing(required) // returns slice of missing permission bits
names := memberPerms.Names()             // human-readable permission names
```

`bitfield.Permissions` implements both JSON v2 and stdlib JSON v1 codecs, serializing as Discord string integers (`"8"`).

## Permission Calculation (`permissions` and Entity Helpers)

When `StateCache` holds roles and channel overwrites, resolve effective permissions directly on `*discord.Member` or `*discord.Channel`:

```go
basePerms, err := member.Permissions(ctx)
chanPerms, err := channel.PermissionsForMember(ctx, member)
// Or by user ID:
chanPerms, err = channel.PermissionsFor(ctx, userID)
```

For stateless calculation outside `Client`, call `permissions.ComputeBasePermissions`, `permissions.ComputeBasePermissionsAt`, and `permissions.ComputeChannelPermissions` directly:

- **Guild owner & Administrator**: Always evaluate to `bitfield.PermissionsAll`.
- **Base permissions & timeouts**: `ComputeBasePermissionsAt` (and `ComputeBasePermissions`, using `time.Now()`) checks `member.CommunicationDisabledUntil`. Timed-out non-admin members retain only `bitfield.PermissionViewChannel | bitfield.PermissionReadMessageHistory`.
- **Channel overwrites order**: Applies `@everyone` overwrite (`ID == guildID`), then aggregates allowed and denied role overwrites, then applies the member-specific overwrite last.
- **Threads**: In `Channel.PermissionsForMember`, when a thread's own `PermissionOverwrites` slice is empty and `ParentID` is cached, overwrites are inherited from the cached parent channel.
- **Implicit channel rules**: Missing `PermissionViewChannel` zeroes all channel permissions. Missing `PermissionSendMessages` strips send-dependent permissions (`SendTTSMessages`, `MentionEveryone`, `EmbedLinks`, `AttachFiles`). Missing `PermissionConnect` strips voice permissions (`Speak`, `Stream`, `MuteMembers`, etc.).

## Formatting and Escaping (`formatters`)

### Mentions, Timestamps, and Colors

```go
userTag := formatters.UserMention(userID)           // <@123>
roleTag := formatters.RoleMention(roleID)           // <@&456>
chanTag := formatters.ChannelMention(channelID)                   // <#789>
ts := formatters.Timestamp(time.Now(), formatters.TimestampRelative) // <t:...:R>
color, err := formatters.ParseHexColor("#5865F2")                 // 5793266 (0x5865F2)
```

Also available: `SlashCommandMention`, `CustomEmoji`, `Timestamp`, `TimestampStyle`, `MessageURL`, and `Color*` constants (`ColorBlurple`, `ColorGreen`, `ColorRed`, etc.).

### Markdown Helpers and Safe Escaping

When rendering untrusted user text inside bot messages or code blocks, escape formatting delimiters before interpolation:

```go
safeText := formatters.EscapeMarkdown(userInput)
safeBlock := formatters.CodeBlock("go", formatters.EscapeCodeBlock(codeSnippet))
safeInline := formatters.InlineCode(formatters.EscapeInlineCode(tokenInput))
```

- `EscapeCodeBlock` loops until no ` ``` ` sequence remains, preventing multi-backtick payloads (such as 4+ backticks) from leaving an unescaped triple-backtick fence.
- `EscapeMarkdown` escapes `\`, `*`, `_`, `~`, `` ` ``, `|`, heading prefixes, `-# ` subtext, `>`/`>>>` quote prefixes, bulleted/numbered list markers, and `[text](url)` masked links.
