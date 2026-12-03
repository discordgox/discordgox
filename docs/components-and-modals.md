# Components and Modals

Build interactive message components (buttons, select menus, Components v2 layouts) and modals with client-side validation in `builders/`, then route their `custom_id` callbacks with parametric patterns in `discord.Router`.

## Buttons and Select Menus (Action Rows)

```go
msgBuilder := builders.NewMessage().
	SetContent("Choose an action:").
	AddActionRow(
		builders.NewActionRow(
			builders.NewPrimaryButton("ticket:claim:42", "Claim"),
			builders.NewDangerButton("ticket:close:42", "Close"),
			builders.NewLinkButton("https://discord.com", "Docs"),
		),
	).
	AddActionRow(
		builders.NewActionRow(
			builders.NewStringSelectMenu("role:pick").
				SetPlaceholder("Select a role").
				SetMinValues(1).
				SetMaxValues(1).
				AddOption("Go Developer", "go", "Go channel access", false),
		),
	)
```

Available helpers in `builders`:

- Buttons: `NewPrimaryButton`, `NewSecondaryButton`, `NewSuccessButton`, `NewDangerButton`, `NewLinkButton`, `NewPremiumButton` (or generic `NewButton`)
- Selects: `NewStringSelectMenu`, `NewUserSelectMenu`, `NewRoleSelectMenu`, `NewChannelSelectMenu`, `NewMentionableSelectMenu`
- Layout container: `NewActionRow(...)`

## Parametric Custom ID Routing

`Router` uses `router.Matcher` to match both colon-style (`prefix:{param}`, `prefix/:param`) and slash-style custom IDs, plus trailing wildcards (`{rest...}` or trailing `*`):

```go
r.MustButton("ticket:{action}:{id}", func(c *discord.InteractionContext) error {
	action := c.Params.Value("action")
	ticketID, ok := c.Params.Int("id")
	if !ok {
		_, err := c.ReplyContent(c.Context(), "Invalid ticket ID.", true)
		return err
	}
	_, err := c.ReplyContent(c.Context(), fmt.Sprintf("Action %s on #%d", action, ticketID), true)
	return err
})

r.MustSelectMenu("role:pick", func(c *discord.InteractionContext) error {
	values := c.Values()
	_, err := c.ReplyContent(c.Context(), "Picked: "+strings.Join(values, ", "), true)
	return err
})
```

Notice `c.Params` exposes `Get(key)`, `Value(key)`, `Int(key)`, `Snowflake(key)`, and `Map()`. Matching falls back in order: type-specific matchers (`Button` / `SelectMenu`) first, then `Component` catch-all patterns.

## Components v2

When using Components v2 (`Container`, `Section`, `TextDisplay`, `Thumbnail`, `MediaGallery`, `File`, `Separator`), call `UseComponentsV2()` on `MessageBuilder` (sets `bitfield.MessageFlagIsComponentsV2`, which Discord rejects if legacy `Content` or `Embeds` are non-empty):

```go
card := builders.NewMessage().
	UseComponentsV2().
	AddComponents(
		builders.NewContainer().
			SetAccentColor(0x5865F2).
			AddSection(
				builders.NewSection().
					AddText("## Deployment Ready").
					AddText("Build #128 finished with zero errors.").
					SetThumbnailAccessory(builders.NewThumbnail("https://example.com/icon.png")),
			).
			AddSeparator(builders.NewSeparator().SetDivider(true)).
			AddTextDisplay(builders.NewTextDisplay("-# Cluster eu-west-1")),
	)
```

`card.Build()` runs `Validate()` recursively and flags invalid lengths, empty required IDs, or Components v2 incompatibilities before sending HTTP requests.

## Modals

Build modals using `NewLabel` (wrapping `NewTextInput`, select menus, or `NewFileUpload`) or legacy `AddActionRow(NewActionRow(NewTextInput(...)))`:

```go
modal := builders.NewModal("feedback:submit:99", "Send Feedback").
	AddActionRow(
		builders.NewActionRow(
			builders.NewTextInput("summary", types.TextInputStyleShort).
				SetLabel("Title").
				SetRequired(true).
				SetMinLength(3).
				SetMaxLength(80),
		),
	).
	AddLabel(
		builders.NewLabel("Details",
			builders.NewTextInput("details", types.TextInputStyleParagraph).
				SetPlaceholder("What happened?"),
		),
	)

// Open modal from a slash command or component handler:
// return c.ShowModal(c.Context(), modal)
```

Handle submissions via `r.Modal` / `r.MustModal`:

```go
r.MustModal("feedback:submit:{topic}", func(c *discord.InteractionContext) error {
	title, _ := c.ModalValue("summary")
	details, _ := c.ModalValue("details")
	// Multi-select or file upload modal fields use c.ModalValues("field_id")
	_, err := c.ReplyContent(c.Context(), fmt.Sprintf("[%s] %s\n%s", c.Params.Value("topic"), title, details), true)
	return err
})
```
