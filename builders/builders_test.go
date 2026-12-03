package builders

import (
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/formatters"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func TestEmbedBuilderValidationAndClone(t *testing.T) {
	eb := NewEmbed().
		SetTitle("Türkçe Başlık ŞĞÜİÖÇ").
		SetDescriptionf("Toplam %d üye", 42).
		SetColor(0x000000).
		AddField("Alan 1", "Değer 1", true).
		AddField("Alan 2", "Değer 2", true).
		SetFooter("Alt Bilgi", "https://example.com/icon.png").
		SetTimestampNow()

	data, err := eb.Build()
	if err != nil {
		t.Fatalf("Embed Build failed: %v", err)
	}

	raw, err := jsonv2.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"color":0`) {
		t.Fatalf("expected black color 0x000000 in JSON, got %s", raw)
	}

	// EmbedFrom must clone without mutating the source embed.
	cloned := EmbedFrom(data).SetTitle("Yeni Başlık").SpliceFields(0, 1)
	clonedData, err := cloned.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Fields) != 2 || len(clonedData.Fields) != 1 || data.Title == clonedData.Title {
		t.Fatalf("EmbedFrom mutated original embed")
	}

	// Verify UTF-8 rune count limit check (> 6000 runes rejected).
	tooLong := NewEmbed().
		SetTitle(strings.Repeat("ş", 200)).
		SetDescription(strings.Repeat("ğ", 4000)).
		AddField("f1", strings.Repeat("ü", 1000), false).
		AddField("f2", strings.Repeat("ö", 900), false)
	if err := tooLong.Validate(); err == nil {
		t.Fatal("expected 6000-char embed limit validation error")
	}

	// Empty embed rejected.
	if err := NewEmbed().Validate(); err == nil {
		t.Fatal("expected empty embed validation error")
	}
}

func TestSlashCommandBuilderValidation(t *testing.T) {
	cmd := NewSlashCommand("ayarlar", "Sunucu ayarlarını yönetir").
		SetDefaultMemberPermissions(bitfield.PermissionManageGuild).
		SetIntegrationTypes(types.ApplicationIntegrationGuildInstall, types.ApplicationIntegrationUserInstall).
		SetContexts(types.InteractionContextGuild).
		AddSubcommandGroup(
			NewSubcommandGroup("kanal", "Kanal ayarları").
				AddSubcommand(
					NewSubcommand("ekle", "Kanal ekler").
						AddOptions(
							ChannelOption("hedef", "Hedef kanal").SetRequired(true).AddChannelTypes(types.ChannelTypeGuildText),
							StringOption("mod", "Çalışma modu").AddChoice("Hızlı", "fast").AddChoice("Normal", "normal"),
						),
				),
		)

	built, err := cmd.Build()
	if err != nil {
		t.Fatalf("SlashCommand Build failed: %v", err)
	}
	if built.Name != "ayarlar" || len(built.Options) != 1 {
		t.Fatalf("unexpected built command: %+v", built)
	}

	// Uppercase name must fail.
	if err := NewSlashCommand("Ayarlar", "desc").Validate(); err == nil {
		t.Fatal("expected uppercase slash command name error")
	}

	// Required option after optional option must fail.
	badOrder := NewSlashCommand("test", "desc").AddOptions(
		StringOption("opt1", "optional first"),
		StringOption("req2", "required second").SetRequired(true),
	)
	if err := badOrder.Validate(); err == nil || !strings.Contains(err.Error(), "required options must appear before optional") {
		t.Fatalf("expected required-order validation error, got %v", err)
	}

	// Autocomplete + Choices conflict must fail.
	badAuto := NewSlashCommand("test", "desc").AddOptions(
		StringOption("q", "query").SetAutocomplete(true).AddChoice("a", "a"),
	)
	if err := badAuto.Validate(); err == nil || !strings.Contains(err.Error(), "autocomplete and static choices") {
		t.Fatalf("expected autocomplete+choices error, got %v", err)
	}
}

func TestInteractiveComponentsAndModalBuilder(t *testing.T) {
	row := NewActionRow(
		NewSuccessButton("ok", "Onayla"),
		NewLinkButton("https://discord.com", "Dokümanlar"),
		NewPremiumButton(987654321),
	)
	if _, err := row.BuildComponent(); err != nil {
		t.Fatalf("ActionRow BuildComponent failed: %v", err)
	}

	// Mixing Button + SelectMenu in one ActionRow must fail.
	badRow := NewActionRow(
		NewPrimaryButton("b1", "Click"),
		NewStringSelectMenu("sel").AddOption("A", "a", "", true),
	)
	if err := badRow.Validate(); err == nil {
		t.Fatal("expected error when mixing Button and SelectMenu in ActionRow")
	}

	// Modal with Label + TextInput + FileUpload.
	modal := NewModal("feedback_modal", "Geri Bildirim").
		AddTextDisplay(NewTextDisplay("Lütfen detayları girin:")).
		AddLabel(NewLabel("Konu", NewTextInput("subject", types.TextInputStyleShort).SetRequired(true))).
		AddLabel(NewLabel("Ek Dosya", NewFileUpload("proof").SetMaxValues(2)))
	cb, err := modal.BuildCallback()
	if err != nil {
		t.Fatalf("Modal BuildCallback failed: %v", err)
	}
	if cb.Type != types.InteractionCallbackModal || len(cb.Data.Components) != 3 {
		t.Fatalf("unexpected Modal callback: %+v", cb)
	}
}

func TestComponentsV2AndMessageBuilder(t *testing.T) {
	card := NewContainer().
		SetAccentColor(formatters.ColorBlurple).
		AddTextDisplay(NewTextDisplay("### Sistem Durumu")).
		AddSeparator(SeparatorSmall()).
		AddSection(
			NewSection().
				AddText("Tüm servisler aktif.").
				SetButtonAccessory(NewSecondaryButton("refresh", "Yenile")),
		).
		AddFile(NewFileComponent("report.txt")).
		AddMediaGallery(NewMediaGallery().AddItem("https://example.com/chart.png", "Grafik", false))

	msg := NewMessage().
		UseComponentsV2().
		AddComponents(card).
		AddFile("report.txt", []byte("ok"))

	params, err := msg.Build()
	if err != nil {
		t.Fatalf("Components v2 Message Build failed: %v", err)
	}
	if !params.Flags.ValueOr(0).Has(bitfield.MessageFlagIsComponentsV2) {
		t.Fatal("expected MessageFlagIsComponentsV2")
	}
	if CountComponents(params.Components) < 7 {
		t.Fatalf("unexpected recursive component count: %d", CountComponents(params.Components))
	}

	// Mutual exclusion: UseComponentsV2 + Content must fail locally before HTTP call.
	invalidV2 := NewMessage().
		UseComponentsV2().
		SetContent("yasak içerik").
		AddComponents(NewTextDisplay("merhaba"))
	if err := invalidV2.Validate(); err == nil || !strings.Contains(err.Error(), "MessageFlagIsComponentsV2") {
		t.Fatalf("expected Components v2 + Content conflict error, got %v", err)
	}
}

func TestPollBuilderValidation(t *testing.T) {
	p := NewPoll("En iyi Go JSON motoru?").
		AddAnswer("encoding/json/v2", nil).
		AddAnswer("encoding/json v1", nil).
		SetDurationHours(24).
		SetMultiSelect(false)

	data, err := p.Build()
	if err != nil {
		t.Fatalf("Poll Build failed: %v", err)
	}
	if data.Duration.ValueOr(0) != 24 || len(data.Answers) != 2 {
		t.Fatalf("unexpected PollData: %+v", data)
	}

	if err := NewPoll("soru").AddAnswer("tek", nil).SetDurationHours(900).Validate(); err == nil {
		t.Fatal("expected duration > 768h validation error")
	}
}

func TestMessageBuilderImmutabilityOnReplyAndCloneRef(t *testing.T) {
	mb := NewMessage().
		SetContent("reusable").
		SetReply(100, true)

	ephResp, _, err := mb.BuildInteractionReply(true)
	if err != nil {
		t.Fatalf("BuildInteractionReply(true): %v", err)
	}
	if !ephResp.Data.Flags.ValueOr(0).Has(bitfield.MessageFlagEphemeral) {
		t.Fatalf("expected MessageFlagEphemeral on ephemeral reply, got %v", ephResp.Data.Flags)
	}

	pubResp, _, err := mb.BuildInteractionReply(false)
	if err != nil {
		t.Fatalf("BuildInteractionReply(false): %v", err)
	}
	if pubResp.Data.Flags.ValueOr(0).Has(bitfield.MessageFlagEphemeral) {
		t.Fatalf("ephemeral BuildInteractionReply(true) mutated builder for subsequent non-ephemeral reply: %v", pubResp.Data.Flags)
	}

	p1, err := mb.Build()
	if err != nil {
		t.Fatalf("Build #1: %v", err)
	}
	p1.MessageReference.MessageID = option.Some(snowflake.ID(999))
	p2, err := mb.Build()
	if err != nil {
		t.Fatalf("Build #2: %v", err)
	}
	if p2.MessageReference == nil || p2.MessageReference.MessageID.ValueOr(0) != 100 {
		t.Fatalf("mutating Build().MessageReference leaked into builder: %+v", p2.MessageReference)
	}
}

func TestBuilderValidationGaps(t *testing.T) {
	t.Run("combined embed character limit", func(t *testing.T) {
		longText := strings.Repeat("a", 3500)
		e1 := NewEmbed().SetDescription(longText)
		e2 := NewEmbed().SetDescription(longText)
		if err := NewMessage().AddEmbeds(e1).Validate(); err != nil {
			t.Fatalf("single 3500-char embed failed unexpectedly: %v", err)
		}
		if err := NewMessage().AddEmbeds(e1, e2).Validate(); err == nil || !strings.Contains(err.Error(), "6000") {
			t.Fatalf("expected combined 6000-char embed error, got %v", err)
		}
	})

	t.Run("legacy non-ActionRow top-level components rejected", func(t *testing.T) {
		td := NewTextDisplay("hello")
		if err := NewMessage().AddComponents(td).Validate(); err == nil || !strings.Contains(err.Error(), "ActionRow") {
			t.Fatalf("expected legacy ActionRow error without UseComponentsV2, got %v", err)
		}
		if err := NewMessage().UseComponentsV2().AddComponents(td).Validate(); err != nil {
			t.Fatalf("v2 message with TextDisplay failed unexpectedly: %v", err)
		}
	})

	t.Run("RoleBuilder SetHexColor uses ParseHexColor", func(t *testing.T) {
		for _, bad := range []string{"+12345", "-12345", "#12345"} {
			if err := NewRole().SetHexColor(bad); err == nil {
				t.Fatalf("SetHexColor(%q) succeeded, want error", bad)
			}
		}
		for _, good := range []string{"0x5865F2", "#5865F2", "5865F2"} {
			rb := NewRole()
			if err := rb.SetHexColor(good); err != nil {
				t.Fatalf("SetHexColor(%q) error: %v", good, err)
			}
			if rb.color.ValueOr(0) != 0x5865F2 {
				t.Fatalf("SetHexColor(%q) color = %#x, want 0x5865F2", good, rb.color.ValueOr(0))
			}
		}
	})

	t.Run("SelectMenu and FileUpload implicit max_values=1", func(t *testing.T) {
		badSel := NewStringSelectMenu("sel").AddOption("A", "a", "", false).SetMinValues(2)
		if err := badSel.Validate(); err == nil || !strings.Contains(err.Error(), "min_values") {
			t.Fatalf("SelectMenu with MinValues=2 and unset MaxValues = %v, want error", err)
		}
		if err := NewStringSelectMenu("sel").AddOption("A", "a", "", false).SetMinValues(1).Validate(); err != nil {
			t.Fatalf("SelectMenu with MinValues=1 and unset MaxValues failed: %v", err)
		}
		if err := NewStringSelectMenu("sel").AddOption("A", "a", "", false).AddOption("B", "b", "", false).SetMinValues(2).SetMaxValues(2).Validate(); err != nil {
			t.Fatalf("SelectMenu with MinValues=2 MaxValues=2 failed: %v", err)
		}

		if err := NewFileUpload("fu").SetMinValues(2).Validate(); err == nil || !strings.Contains(err.Error(), "min_values") {
			t.Fatalf("FileUpload with MinValues=2 and unset MaxValues = %v, want error", err)
		}
		if err := NewFileUpload("fu").SetMinValues(1).Validate(); err != nil {
			t.Fatalf("FileUpload with MinValues=1 failed: %v", err)
		}
		if err := NewFileUpload("fu").SetMinValues(2).SetMaxValues(3).Validate(); err != nil {
			t.Fatalf("FileUpload with MinValues=2 MaxValues=3 failed: %v", err)
		}
	})

	t.Run("LabelBuilder child component types", func(t *testing.T) {
		for _, valid := range []ComponentBuilder{
			NewTextInput("ti", types.TextInputStyleShort),
			NewUserSelectMenu("us"),
			NewFileUpload("fu"),
		} {
			if err := NewLabel("Valid", valid).Validate(); err != nil {
				t.Fatalf("Label with %T failed: %v", valid, err)
			}
		}
		for _, invalid := range []ComponentBuilder{
			NewPrimaryButton("btn", "Click"),
			NewTextDisplay("text"),
			NewActionRow(NewPrimaryButton("btn", "Click")),
		} {
			if err := NewLabel("Invalid", invalid).Validate(); err == nil {
				t.Fatalf("Label with invalid child %T passed validation", invalid)
			}
		}
	})
}
