package builders

import (
	"bytes"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

func TestActivityAndPresenceBuilders(t *testing.T) {
	t.Parallel()

	actCustom := NewCustomStatus("On air").
		SetEmoji("fire", 123, true).
		Build()
	if actCustom.Type != types.ActivityTypeCustom || actCustom.State.ValueOr("") != "On air" || actCustom.Emoji == nil || !actCustom.Emoji.Animated.ValueOr(false) {
		t.Fatalf("unexpected custom status activity: %+v", actCustom)
	}

	actStream := NewStreamingActivity("Coding", "https://twitch.tv/discord").
		SetDetails("Go 1.27").
		SetState("Phase 4").
		Build()
	if actStream.Type != types.ActivityTypeStreaming || actStream.URL.ValueOr("") != "https://twitch.tv/discord" {
		t.Fatalf("unexpected streaming activity: %+v", actStream)
	}

	activities := []*ActivityBuilder{
		NewActivity("Generic", types.ActivityTypePlaying),
		NewPlayingActivity("Chess"),
		NewListeningActivity("Lo-Fi"),
		NewWatchingActivity("Logs"),
		NewCompetingActivity("Hackathon").SetURL("https://example.com"),
	}

	since := time.Unix(1700000000, 0).UTC()
	p := NewPresence().
		SetStatus(types.PresenceStatusDND).
		SetAFK(false).
		SetSince(since).
		AddActivities(activities...).
		AddRawActivities(actCustom, actStream).
		Build()

	if p.Status != types.PresenceStatusDND || len(p.Activities) != 7 {
		t.Fatalf("unexpected presence: %+v", p)
	}
	if p.AFK {
		t.Fatalf("expected explicit AFK=false, got true")
	}

	raw, err := jsonv2.Marshal(p)
	if err != nil {
		t.Fatalf("json marshal presence: %v", err)
	}
	if !strings.Contains(string(raw), `"afk":false`) {
		t.Fatalf("expected explicit afk:false in JSON: %s", raw)
	}
}

func TestChannelBuilderComprehensive(t *testing.T) {
	t.Parallel()

	orig := types.ChannelData{
		ID:    100,
		Name:  option.Value("old-forum"),
		Type:  types.ChannelTypeGuildForum,
		Topic: option.Value("Old topic"),
		PermissionOverwrites: []types.PermissionOverwriteData{
			{ID: 1, Type: types.OverwriteTypeRole, Allow: bitfield.PermissionViewChannel},
		},
	}

	cb := ChannelFrom(orig).
		SetName("new-forum").
		SetType(types.ChannelTypeGuildForum).
		SetParent(200).
		ClearTopic().
		SetRateLimitPerUser(10).
		AddMemberOverwrite(42, bitfield.PermissionSendMessages, bitfield.PermissionMentionEveryone).
		SetDefaultAutoArchiveDuration(1440).
		SetDefaultReactionEmoji(&types.DefaultReactionData{EmojiName: option.Value("🔥")}).
		SetAvailableTags(types.ForumTagData{ID: 7, Name: "bug", Moderated: true}).
		SetDefaultSortOrder(1).
		SetDefaultForumLayout(2).
		SetDefaultThreadRateLimitPerUser(15).
		SetFlags(bitfield.ChannelFlagPinned)

	if err := cb.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	createParams, err := cb.BuildCreate()
	if err != nil {
		t.Fatalf("BuildCreate error: %v", err)
	}
	if createParams.Name != "new-forum" || len(createParams.PermissionOverwrites) != 2 {
		t.Fatalf("unexpected createParams: %+v", createParams)
	}
	if len(orig.PermissionOverwrites) != 1 {
		t.Fatalf("ChannelFrom mutated original overwrites slice")
	}

	modParams, err := cb.ClearParent().ClearOverwrites().
		SetType(types.ChannelTypeGuildVoice).
		SetBitrate(64000).
		SetUserLimit(25).
		SetArchived(true).
		SetAutoArchiveDuration(60).
		SetLocked(false).
		BuildModify()
	if err != nil {
		t.Fatalf("BuildModify error: %v", err)
	}
	if !modParams.ParentID.IsNull() || !modParams.Topic.IsNull() {
		t.Fatalf("expected cleared parent/topic to serialize null: %+v", modParams)
	}
	raw, err := jsonv2.Marshal(modParams)
	if err != nil {
		t.Fatalf("marshal modParams: %v", err)
	}
	if !strings.Contains(string(raw), `"parent_id":null`) || !strings.Contains(string(raw), `"topic":null`) {
		t.Fatalf("expected explicit nulls in JSON: %s", raw)
	}

	// Invalid channel cases.
	if err := NewChannel("", types.ChannelTypeGuildText).Validate(); err == nil {
		t.Fatal("expected empty channel name validation error")
	}
	if err := NewChannel("bad-voice", types.ChannelTypeGuildVoice).SetBitrate(1000).SetUserLimit(100).Validate(); err == nil {
		t.Fatal("expected invalid bitrate/userlimit validation error")
	}
}

func TestAutoModRoleAndScheduledEventBuilders(t *testing.T) {
	t.Parallel()

	// AutoModRuleBuilder
	rule := NewAutoModRule("anti-spam", types.AutoModEventMessageSend, types.AutoModTriggerKeyword).
		SetName("Anti Spam Guard").
		SetEventType(types.AutoModEventMessageSend).
		SetTriggerType(types.AutoModTriggerKeyword).
		SetKeywordFilter("badword").
		AddKeywords("spam").
		SetRegexPatterns("https?://evil\\.").
		AddRegexPatterns("discord\\.gg/bad").
		SetPresets(types.AutoModPresetProfanity).
		SetAllowList("goodword").
		SetMentionTotalLimit(5).
		SetMentionRaidProtection(true).
		AddBlockMessageAction("Blocked").
		AddSendAlertAction(999).
		AddTimeoutAction(60).
		AddBlockMemberInteractionAction().
		ExemptRoles(10, 11).
		ExemptChannels(20).
		SetEnabled(false)

	createRule, err := rule.BuildCreate()
	if err != nil {
		t.Fatalf("AutoMod BuildCreate error: %v", err)
	}
	if en, ok := createRule.Enabled.Unwrap(); !ok || en {
		t.Fatalf("expected Enabled=false explicitly, got (%v, %v)", en, ok)
	}
	modRule, err := rule.BuildModify()
	if err != nil {
		t.Fatalf("AutoMod BuildModify error: %v", err)
	}
	if len(modRule.Actions) != 4 {
		t.Fatalf("expected 4 actions, got %d", len(modRule.Actions))
	}
	if err := NewAutoModRule("", types.AutoModEventMessageSend, types.AutoModTriggerKeyword).Validate(); err == nil {
		t.Fatal("expected empty AutoMod rule validation error")
	}

	// RoleBuilder
	existingRole := types.RoleData{ID: 55, Name: "Mod", Permissions: bitfield.PermissionKickMembers, Color: 0x112233}
	rb := RoleFrom(existingRole).
		SetName("Senior Mod").
		SetPermissions(bitfield.PermissionBanMembers).
		Allow(bitfield.PermissionManageMessages).
		MustSetHexColor("#5865F2").
		SetHoist(true).
		SetMentionable(true).
		SetIcon("data:image/png;base64,AA==").
		ClearIcon().
		SetUnicodeEmoji("🛡️").
		ClearUnicodeEmoji()

	roleCreate, err := rb.Build()
	if err != nil {
		t.Fatalf("Role BuildCreate error: %v", err)
	}
	if c, ok := roleCreate.Color.Get(); !ok || c != 0x5865F2 {
		t.Fatalf("unexpected role color: %+v", roleCreate.Color)
	}
	roleMod, err := rb.SetColor(0).Build()
	if err != nil {
		t.Fatalf("Role BuildModify error: %v", err)
	}
	if c, ok := roleMod.Color.Get(); !ok || c != 0 {
		t.Fatalf("expected explicit 0 role color, got (%v, %v)", c, ok)
	}
	if err := NewRole().SetHexColor("not-hex"); err == nil {
		t.Fatal("expected invalid hex color error")
	}
	if err := NewRole().SetName(strings.Repeat("x", 101)).Validate(); err == nil {
		t.Fatal("expected long role name error")
	}

	// ScheduledEventBuilder
	start := time.Now().UTC().Add(time.Hour)
	end := start.Add(2 * time.Hour)
	se := NewScheduledEvent("Townhall", types.ScheduledEventEntityExternal, start).
		SetName("Community Townhall").
		SetEntityType(types.ScheduledEventEntityExternal).
		SetPrivacyLevel(types.ScheduledEventPrivacyGuildOnly).
		SetStartTime(start).
		SetEndTime(end).
		SetLocation("Main Stage").
		SetDescription("Monthly Q&A").
		SetImage("data:image/png;base64,AA==").
		SetRecurrenceRule(types.ScheduledEventRecurrenceRule{Start: start, Frequency: 2, Interval: 1}).
		SetStatus(types.ScheduledEventStatusScheduled)

	seCreate, err := se.BuildCreate()
	if err != nil {
		t.Fatalf("ScheduledEvent BuildCreate error: %v", err)
	}
	if seCreate.Name != "Community Townhall" || !seCreate.ScheduledEndTime.IsSome() {
		t.Fatalf("unexpected ScheduledEvent create params: %+v", seCreate)
	}
	seMod, err := se.ClearChannel().ClearDescription().ClearImage().ClearRecurrenceRule().
		SetChannel(888).
		BuildModify()
	if err != nil {
		t.Fatalf("ScheduledEvent BuildModify error: %v", err)
	}
	if !seMod.Description.IsNull() || !seMod.Image.IsNull() || !seMod.RecurrenceRule.IsNull() {
		t.Fatalf("expected cleared fields to be explicit null: %+v", seMod)
	}
	if err := NewScheduledEvent("", types.ScheduledEventEntityExternal, start).Validate(); err == nil {
		t.Fatal("expected empty scheduled event name error")
	}
}

func TestEmbedMessageAndPollBuilders(t *testing.T) {
	t.Parallel()

	ts := time.Unix(1700000000, 0).UTC()
	eb := NewEmbed().
		SetTitle("Status").
		SetURL("https://example.com").
		SetDescription("All systems nominal").
		MustSetHexColor("#00FF00").
		SetAuthor("Bot", "https://example.com/a.png", "https://example.com").
		SetThumbnail("https://example.com/t.png").
		SetImage("https://example.com/i.png").
		SetFooter("Footer", "https://example.com/f.png").
		SetTimestamp(ts).
		SetFields(types.EmbedFieldData{Name: "F1", Value: "V1"}).
		AddFields(types.EmbedFieldData{Name: "F2", Value: "V2"})
	if eb.TotalCharacters() == 0 {
		t.Fatal("expected positive TotalCharacters")
	}
	if err := NewEmbed().SetHexColor("xyz"); err == nil {
		t.Fatal("expected invalid embed hex error")
	}
	cleared := eb.ClearAuthor().ClearFooter().ClearColor().Data()
	if cleared.Author != nil || cleared.Footer != nil || cleared.Color.IsSome() {
		t.Fatalf("expected cleared embed metadata: %+v", cleared)
	}

	poll := NewPoll("Favorite language?").
		AddAnswer("Go", &types.EmojiData{Name: option.Value("🐹")}).
		AddAnswer("Rust", nil).
		SetDurationHours(24).
		SetMultiSelect(true)
	if err := poll.Validate(); err != nil {
		t.Fatalf("valid poll failed: %v", err)
	}
	if err := NewPoll("Broken").SetDurationHours(999).Validate(); err == nil {
		t.Fatal("expected invalid poll validation error")
	}

	am := NewAllowedMentions().
		ParseUsers().
		ParseRoles().
		ParseEveryone().
		AllowUsers(1, 2).
		AllowRoles(3).
		SetRepliedUser(true).
		SuppressAll()
	if len(am.Build().Parse) != 0 {
		t.Fatalf("expected SuppressAll to clear Parse slice")
	}

	mb := NewMessage().
		SetContentf("Hello %s", "world").
		SetTTS(false).
		SetEphemeral(true).
		SuppressEmbeds(true).
		SuppressNotifications(true).
		SetAllowedMentions(NewAllowedMentions().ParseUsers().SetRepliedUser(true)).
		SetReply(9999, false).
		SetPoll(poll).
		AddFile("hello.txt", []byte("hello")).
		AddReaderFile("stream.txt", "text/plain", bytes.NewReader([]byte("stream"))).
		AddEmbeds(NewEmbed().SetTitle("Attached").SetColor(0)).
		AddActionRow(NewActionRow(NewPrimaryButton("btn_1", "Click").SetEmoji("👍", 0, false)))

	createMsg, err := mb.Build()
	if err != nil {
		t.Fatalf("Message Build error: %v", err)
	}
	if len(createMsg.Files) != 2 || len(createMsg.Embeds) != 1 || createMsg.Poll == nil {
		t.Fatalf("unexpected createMsg: %+v", createMsg)
	}
	if len(createMsg.Attachments) != 2 || createMsg.Attachments[0].ID != 0 || createMsg.Attachments[0].Filename != "hello.txt" {
		t.Fatalf("unexpected createMsg Attachments: %+v", createMsg.Attachments)
	}
	if tts, ok := createMsg.TTS.Unwrap(); !ok || tts {
		t.Fatalf("expected explicit TTS=false, got (%v, %v)", tts, ok)
	}

	editMsg, err := mb.BuildEdit()
	if err != nil {
		t.Fatalf("Message BuildEdit error: %v", err)
	}
	if !editMsg.Content.IsValue() || len(editMsg.Files) != 2 {
		t.Fatalf("unexpected editMsg: %+v", editMsg)
	}
	if !editMsg.Attachments.IsValue() || len(editMsg.Attachments.ValueOr(nil)) != 2 {
		t.Fatalf("expected BuildEdit Attachments to be populated, got %+v", editMsg.Attachments)
	}

	cbResp, files, err := mb.BuildInteractionReply(true)
	if err != nil {
		t.Fatalf("Message BuildInteractionReply error: %v", err)
	}
	if len(files) != 2 || cbResp.Data == nil {
		t.Fatalf("unexpected BuildInteractionReply: %+v", cbResp)
	}
	if len(cbResp.Data.Attachments) != 2 || cbResp.Data.Attachments[0].ID != 0 || cbResp.Data.Attachments[0].Filename != "hello.txt" {
		t.Fatalf("unexpected BuildInteractionReply Attachments: %+v", cbResp.Data.Attachments)
	}

	for _, marshal := range []struct {
		name string
		fn   func(any) ([]byte, error)
	}{
		{"jsonv2", func(v any) ([]byte, error) { return jsonv2.Marshal(v) }},
		{"jsonv1", jsonv1.Marshal},
	} {
		raw, merr := marshal.fn(cbResp.Data.Attachments[0])
		if merr != nil {
			t.Fatalf("%s marshal AttachmentData: %v", marshal.name, merr)
		}
		s := string(raw)
		if !strings.Contains(s, `"id":"0"`) || !strings.Contains(s, `"filename":"hello.txt"`) {
			t.Fatalf("%s AttachmentData missing id/filename: %s", marshal.name, s)
		}
		if strings.Contains(s, `"size"`) || strings.Contains(s, `"url"`) || strings.Contains(s, `"proxy_url"`) {
			t.Fatalf("%s AttachmentData should omit empty size/url/proxy_url: %s", marshal.name, s)
		}
	}
}

func TestCommandOptionsAndComponentsV2AndModals(t *testing.T) {
	t.Parallel()

	cmd := NewSlashCommand("complex", "Complex command").
		SetNameLocalization(types.LocaleTurkish, "karmasik").
		SetDescriptionLocalization(types.LocaleTurkish, "Karmasik komut").
		SetDefaultMemberPermissions(bitfield.PermissionManageMessages).
		ClearDefaultMemberPermissions().
		SetNSFW(false).
		AddOptions(
			StringOption("s", "str").SetMinLength(1).SetMaxLength(20).SetAutocomplete(true).
				SetNameLocalization(types.LocaleTurkish, "metin").SetDescriptionLocalization(types.LocaleTurkish, "metin alani"),
			IntegerOption("i", "int").SetMinValue(1).SetMaxValue(10).AddChoices(types.ApplicationCommandOptionChoice{Name: "One", Value: 1}),
			NumberOption("n", "num").SetMinValue(0.5).SetMaxValue(9.5),
			BooleanOption("b", "bool"),
			UserOption("u", "user"),
			RoleOption("r", "role"),
			MentionableOption("m", "mention"),
			AttachmentOption("a", "att"),
		)
	builtCmd, err := cmd.Build()
	if err != nil {
		t.Fatalf("complex slash command build error: %v", err)
	}
	if len(builtCmd.Options) != 8 || !builtCmd.DefaultMemberPermissions.IsNull() {
		t.Fatalf("unexpected builtCmd: %+v", builtCmd)
	}

	userCtx, err := NewUserContextCommand("Inspect User").
		SetNameLocalization(types.LocaleTurkish, "Kullanıcıyı İncele").
		SetDefaultMemberPermissions(bitfield.PermissionKickMembers).
		SetIntegrationTypes(types.ApplicationIntegrationGuildInstall).
		SetContexts(types.InteractionContextGuild).
		SetNSFW(false).
		Build()
	if err != nil || userCtx.Type.ValueOr(0) != types.ApplicationCommandTypeUser {
		t.Fatalf("NewUserContextCommand = (%+v, %v)", userCtx, err)
	}
	msgCtx, err := NewMessageContextCommand("Bookmark").Build()
	if err != nil || msgCtx.Type.ValueOr(0) != types.ApplicationCommandTypeMessage {
		t.Fatalf("NewMessageContextCommand = (%+v, %v)", msgCtx, err)
	}
	if err := NewUserContextCommand("").Validate(); err == nil {
		t.Fatal("expected empty context menu name validation error")
	}

	// Components v1 + v2 + Modal
	btnDanger := NewDangerButton("del", "Delete").SetID(1).SetDisabled(true)
	btnLink := NewLinkButton("https://discord.com", "Docs")
	btnSec := NewSecondaryButton("sec", "Secondary")
	btnSucc := NewSuccessButton("ok", "OK")
	btnPrem := NewPremiumButton(snowflake.ID(777))
	btnCustom := NewButton().SetStyle(types.ButtonStylePrimary).SetCustomID("custom").SetLabel("Custom").SetURL("")

	selStr := NewStringSelectMenu("sel_str").SetPlaceholder("Choose").SetMinValues(1).SetMaxValues(2).SetRequired(true).
		AddOption("Alpha", "a", "First", true).
		AddOptions(types.SelectMenuOption{Label: "Beta", Value: "b"})
	selUser := NewUserSelectMenu("sel_user").AddDefaultValues(types.SelectDefaultValue{ID: 1, Type: types.SelectDefaultUser}).SetDisabled(false)
	selRole := NewRoleSelectMenu("sel_role")
	selChan := NewChannelSelectMenu("sel_chan").AddChannelTypes(types.ChannelTypeGuildText)
	selMent := NewMentionableSelectMenu("sel_ment")

	td := NewTextDisplayf("**Header %d**", 1).SetID(10)
	thumb := NewThumbnail("https://example.com/img.png").SetID(11).SetDescription("Thumb").SetSpoiler(false)
	sec := NewSection().SetID(12).AddText("Left").AddTextDisplays(td).SetThumbnailAccessory(thumb)
	secBtn := NewSection().AddText("With button").SetButtonAccessory(btnSucc)
	sepSmall := SeparatorSmall().SetID(13).SetDivider(true)
	sepLarge := SeparatorLarge().SetSpacing(types.SeparatorSpacingLarge)
	gallery := NewMediaGallery().SetID(14).AddItem("https://example.com/1.png", "pic", false)
	fileComp := NewFileComponent("report.pdf").SetID(15).SetSpoiler(true)

	cont := NewContainer().SetID(16).SetSpoiler(false)
	if err := cont.SetHexAccentColor("#5865F2"); err != nil {
		t.Fatalf("SetHexAccentColor error: %v", err)
	}
	cont.AddSection(sec, secBtn).
		AddSeparator(sepSmall, sepLarge).
		AddMediaGallery(gallery).
		AddFile(fileComp).
		AddTextDisplay(NewTextDisplay("Note")).
		AddActionRow(NewActionRow(btnDanger, btnLink, btnSec, btnPrem, btnCustom), NewActionRow(selStr), NewActionRow(selUser), NewActionRow(selRole), NewActionRow(selChan), NewActionRow(selMent))

	msgV2, err := NewMessage().UseComponentsV2().AddComponents(cont).Build()
	if err != nil {
		t.Fatalf("Components v2 message build error: %v", err)
	}
	if n := CountComponents(msgV2.Components); n < 10 {
		t.Fatalf("expected >=10 counted components, got %d", n)
	}
	if err := NewContainer().SetHexAccentColor("bad"); err == nil {
		t.Fatal("expected invalid container hex error")
	}

	// Modal with Label, TextInput, FileUpload, TextDisplay, ActionRow
	ti := NewTextInput("reason", types.TextInputStyleParagraph).
		SetID(20).SetPlaceholder("Explain").SetValue("Default").SetMinLength(3).SetMaxLength(200).SetRequired(true)
	tiLegacy := NewTextInput("short", types.TextInputStyleShort).SetLabel("Short label")
	fu := NewFileUpload("evidence").SetID(21).SetMinValues(1).SetMaxValues(3).SetRequired(false)
	lbl1 := NewLabel("Reason", ti).SetID(22).SetDescription("Provide details")
	lbl2 := NewLabel("Evidence", fu)

	modalCB, err := NewModal("mod_form", "Moderation Form").
		AddLabel(lbl1, lbl2).
		AddTextDisplay(NewTextDisplay("Instructions")).
		AddActionRow(NewActionRow(tiLegacy)).
		BuildCallback()
	if err != nil {
		t.Fatalf("Modal BuildCallback error: %v", err)
	}
	if modalCB.Data == nil || len(modalCB.Data.Components) != 4 {
		t.Fatalf("unexpected modalCB: %+v", modalCB)
	}
}
