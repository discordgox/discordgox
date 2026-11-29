package main

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/rest"
	"github.com/discordgox/discord.go/types"
	"github.com/discordgox/discord.go/voice"
)

func registerManagementRoutes(r *discord.Router, c *discord.Client, logger *slog.Logger) {
	requireManageGuild := discord.RequirePermissionsMiddleware(bitfield.PermissionManageGuild)

	// 1. /admin (SubcommandGroups + Subcommands + SubManagers + iter.Seq2 Paginators + Reason Audit Logs)
	adminCmd := builders.NewSlashCommand("admin", "Sub-manager, Paginator, AutoMod, Etkinlik ve AuditLog canli testleri").
		SetContexts(types.InteractionContextGuild).
		AddSubcommandGroup(
			builders.NewSubcommandGroup("role", "Rol yonetimi sub-manager testleri").
				AddSubcommand(
					builders.NewSubcommand("list", "Onbellek ve REST rol listesini karsilastir"),
					builders.NewSubcommand("create", "Test rolu olustur ve silme butonu ekle (ManageGuild gerekir)").
						AddOptions(
							builders.StringOption("name", "Olusturulacak test rolunun adi").SetRequired(true).SetMaxLength(50),
							builders.StringOption("hex_color", "Opsiyonel 6 haneli hex renk (#57F287)").SetRequired(false).SetMaxLength(10),
						),
				),
			builders.NewSubcommandGroup("channel", "Kanal ve Thread testleri").
				AddSubcommand(
					builders.NewSubcommand("create", "Test metin kanali olustur ve silme butonu ekle (ManageGuild gerekir)").
						AddOptions(
							builders.StringOption("name", "Kanal adi").SetRequired(true).SetMaxLength(50),
							builders.StringOption("topic", "Opsiyonel kanal konusu").SetRequired(false).SetMaxLength(100),
						),
					builders.NewSubcommand("thread", "Bu kanalda yeni bir public thread baslat").
						AddOptions(
							builders.StringOption("name", "Thread adi").SetRequired(true).SetMaxLength(80),
						),
				),
			builders.NewSubcommandGroup("automod", "AutoMod kural testleri").
				AddSubcommand(
					builders.NewSubcommand("list", "Sunucudaki AutoMod kurallarini getir"),
					builders.NewSubcommand("create", "Anahtar kelime tabanli test AutoMod kurali ekle (ManageGuild gerekir)").
						AddOptions(
							builders.StringOption("name", "Kural adi").SetRequired(true).SetMaxLength(80),
							builders.StringOption("keyword", "Engellenecek test kelimesi").SetRequired(true).SetMaxLength(40),
						),
				),
			builders.NewSubcommandGroup("event", "Planlanmis Sunucu Etkinligi (Scheduled Event) testleri").
				AddSubcommand(
					builders.NewSubcommand("list", "Sunucudaki planli etkinlikleri getir"),
					builders.NewSubcommand("create", "Harici test etkinligi olustur (ManageGuild gerekir)").
						AddOptions(
							builders.StringOption("name", "Etkinlik adi").SetRequired(true).SetMaxLength(80),
							builders.StringOption("location", "Etkinlik konumu/URL").SetRequired(true).SetMaxLength(80),
						),
				),
		).
		AddSubcommand(
			builders.NewSubcommand("audit", "AuditLog iter.Seq2 paginator ile son kayitlari cek").
				AddOptions(
					builders.IntegerOption("limit", "Gosterilecek kayit sayisi (1-25)").SetMinValue(1).SetMaxValue(25).SetRequired(false),
				),
			builders.NewSubcommand("history", "Mesaj gecmisi iter.Seq2 paginator testi").
				AddOptions(
					builders.IntegerOption("limit", "Taranacak mesaj sayisi (1-25)").SetMinValue(1).SetMaxValue(25).SetRequired(false),
				),
			builders.NewSubcommand("pins", "Kanaldaki sabitlenmis (Pinned) mesajlari getir"),
			builders.NewSubcommand("invites", "Sunucudaki aktif davet baglantilarini getir"),
			builders.NewSubcommand("expressions", "Sunucu emojileri ve soundboard seslerini listele"),
		)

	r.MustCommand(adminCmd, nil)

	// /admin role subcommands.
	r.SubcommandGroup("admin", "role", "list", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		cached, _ := g.Roles().CacheAll(ctx)
		fetched, err := g.Roles().FetchAll(ctx)
		if err != nil {
			return err
		}
		slices.SortFunc(fetched, func(a, b types.RoleData) int {
			return cmp.Compare(b.Position, a.Position)
		})

		var sb strings.Builder
		limit := min(20, len(fetched))
		for i := range limit {
			rl := fetched[i]
			fmt.Fprintf(&sb, "- %s (`%d`, renk `#%06X`)\n", formatters.RoleMention(rl.ID), rl.ID, rl.Color)
		}
		if len(fetched) > limit {
			fmt.Fprintf(&sb, "\n... ve %d rol daha.", len(fetched)-limit)
		}

		emb := builders.NewEmbed().
			SetTitle("Rol Karsilastirma (Cache vs REST)").
			SetDescription(sb.String()).
			SetColor(formatters.ColorPurple).
			AddField("Onbellek (CacheAll)", fmt.Sprintf("%d", len(cached)), true).
			AddField("REST (FetchAll)", fmt.Sprintf("%d", len(fetched)), true).
			SetTimestampNow()

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	r.SubcommandGroup("admin", "role", "create", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		opts := ictx.Options()
		name, _ := opts.String("name")
		rb := builders.NewRole().SetName(name).SetHoist(false).SetMentionable(true)
		if hex, ok := opts.String("hex_color"); ok && strings.TrimSpace(hex) != "" {
			if err := rb.SetHexColor(hex); err != nil {
				return err
			}
		}

		created, err := g.Roles().CreateBuilder(ctx, rb, rest.WithReason("discord.go testbot rol olusturma testi"))
		if err != nil {
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("Test Rolu Olusturuldu").
			SetDescription(fmt.Sprintf("%s (`%d`) `WithReason` ile olusturuldu.", formatters.RoleMention(created.ID), created.ID)).
			SetColor(max(created.Color, formatters.ColorGreen)).
			SetTimestampNow()
		msg := builders.NewMessage().
			AddEmbeds(emb).
			AddActionRow(
				builders.NewActionRow(
					builders.NewDangerButton(fmt.Sprintf("admin:delrole:%d", created.ID), "Test Rolunu Sil"),
				),
			).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll())
		_, err = ictx.ReplyBuilder(ctx, msg, false, false)
		return err
	}))

	// /admin channel subcommands.
	r.SubcommandGroup("admin", "channel", "create", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		opts := ictx.Options()
		name, _ := opts.String("name")
		cb := builders.NewChannel(name, types.ChannelTypeGuildText)
		if topic, ok := opts.String("topic"); ok && strings.TrimSpace(topic) != "" {
			cb.SetTopic(topic)
		}

		created, err := g.Channels().CreateBuilder(ctx, cb, rest.WithReason("discord.go testbot kanal olusturma testi"))
		if err != nil {
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("Test Kanali Olusturuldu").
			SetDescription(fmt.Sprintf("%s (`%d`) kanali olusturuldu ve onbellege eklendi.", created.Mention(), created.ID())).
			SetColor(formatters.ColorGreen).
			SetTimestampNow()
		msg := builders.NewMessage().
			AddEmbeds(emb).
			AddActionRow(
				builders.NewActionRow(
					builders.NewDangerButton(fmt.Sprintf("admin:delchan:%d", created.ID()), "Test Kanalini Sil"),
				),
			)
		_, err = ictx.ReplyBuilder(ctx, msg, false, false)
		return err
	}))

	r.SubcommandGroup("admin", "channel", "thread", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		name, _ := ictx.Options().String("name")

		ch, ok := c.Channels.Cache(ictx.ChannelID())
		if !ok {
			var err error
			ch, err = c.Channels.Fetch(ctx, ictx.ChannelID())
			if err != nil {
				return err
			}
		}

		th, err := ch.StartThread(ctx, rest.StartThreadParams{
			Name:                name,
			Type:                option.Some(types.ChannelTypePublicThread),
			AutoArchiveDuration: option.Some(60),
		}, rest.WithReason("discord.go testbot thread testi"))
		if err != nil {
			return err
		}

		_, _ = th.SendContent(ctx, "Bu thread `Channel.StartThread` + `Channel.SendContent` testi ile olusturuldu.")

		_, err = ictx.ReplyContent(ctx, fmt.Sprintf("Alt baslik acildi: %s (`%d`)", th.Mention(), th.ID()), false)
		return err
	})

	// /admin automod subcommands.
	r.SubcommandGroup("admin", "automod", "list", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		rules, err := g.AutoMod().FetchAll(ctx)
		if err != nil {
			return err
		}
		var sb strings.Builder
		for _, rule := range rules {
			fmt.Fprintf(&sb, "- **%s** (`%d`) | Etkin: `%t` | Trigger: `%d`\n",
				formatters.EscapeMarkdown(rule.Name), rule.ID, rule.Enabled, rule.TriggerType)
		}
		if sb.Len() == 0 {
			sb.WriteString("Sunucuda kayitli AutoMod kurali yok.")
		}
		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("AutoMod Kurallari (%d)", len(rules))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorOrange).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.SubcommandGroup("admin", "automod", "create", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		opts := ictx.Options()
		name, _ := opts.String("name")
		kw, _ := opts.String("keyword")

		am := builders.NewAutoModRule(name, types.AutoModEventMessageSend, types.AutoModTriggerKeyword).
			SetKeywordFilter(kw).
			AddBlockMessageAction("Bu kelime discord.go testbot AutoMod kurali ile engellendi.").
			SetEnabled(true)

		created, err := g.AutoMod().CreateBuilder(ctx, am, rest.WithReason("discord.go testbot AutoMod testi"))
		if err != nil {
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("AutoMod Kurali Olusturuldu").
			SetDescription(fmt.Sprintf("**%s** (`%d`)\nEngellenen kelime: `%s`", formatters.EscapeMarkdown(created.Name), created.ID, kw)).
			SetColor(formatters.ColorGreen).
			SetTimestampNow()
		msg := builders.NewMessage().
			AddEmbeds(emb).
			AddActionRow(
				builders.NewActionRow(
					builders.NewDangerButton(fmt.Sprintf("admin:delautomod:%d", created.ID), "AutoMod Kuralini Sil"),
				),
			)
		_, err = ictx.ReplyBuilder(ctx, msg, false, false)
		return err
	}))

	// /admin event subcommands.
	r.SubcommandGroup("admin", "event", "list", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		events, err := g.ScheduledEvents().FetchAll(ctx, true)
		if err != nil {
			return err
		}
		var sb strings.Builder
		for _, ev := range events {
			cnt, _ := ev.UserCount.Unwrap()
			fmt.Fprintf(&sb, "- **%s** (`%d`) | Baslangic: %s | Katilimci: `%d`\n",
				formatters.EscapeMarkdown(ev.Name), ev.ID, formatters.Timestamp(ev.ScheduledStartTime, formatters.TimestampRelative), cnt)
		}
		if sb.Len() == 0 {
			sb.WriteString("Sunucuda planli etkinlik bulunmuyor.")
		}
		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Planlanmis Etkinlikler (%d)", len(events))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorBlurple).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.SubcommandGroup("admin", "event", "create", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		opts := ictx.Options()
		name, _ := opts.String("name")
		loc, _ := opts.String("location")

		start := time.Now().Add(1 * time.Hour)
		end := start.Add(2 * time.Hour)
		seb := builders.NewScheduledEvent(name, types.ScheduledEventEntityExternal, start).
			SetEndTime(end).
			SetLocation(loc).
			SetDescription("discord.go ScheduledEventBuilder canli testi")

		created, err := g.ScheduledEvents().CreateBuilder(ctx, seb, rest.WithReason("discord.go testbot etkinlik testi"))
		if err != nil {
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("Planli Etkinlik Olusturuldu").
			SetDescription(fmt.Sprintf("**%s** (`%d`)\nKonum: `%s`\nBaslangic: %s",
				formatters.EscapeMarkdown(created.Name), created.ID, loc, formatters.Timestamp(created.ScheduledStartTime, formatters.TimestampRelative))).
			SetColor(formatters.ColorGreen).
			SetTimestampNow()
		msg := builders.NewMessage().
			AddEmbeds(emb).
			AddActionRow(
				builders.NewActionRow(
					builders.NewDangerButton(fmt.Sprintf("admin:delevent:%d", created.ID), "Etkinligi Sil"),
				),
			)
		_, err = ictx.ReplyBuilder(ctx, msg, false, false)
		return err
	}))

	// /admin direct subcommands (Paginators and Submanagers).
	r.Subcommand("admin", "audit", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		limit := 10
		if v, ok := ictx.Options().Int("limit"); ok && v > 0 {
			limit = int(v)
		}

		var sb strings.Builder
		count := 0
		for entry, err := range g.AuditLogs().Paginate(ctx, rest.GetGuildAuditLogParams{Limit: limit}) {
			if err != nil {
				return err
			}
			uid, _ := entry.UserID.Get()
			reason := entry.Reason.ValueOr("-")
			fmt.Fprintf(&sb, "- `%d` | Tip `%d` | Yetkili %s | Sebep: `%s`\n",
				entry.ID, entry.ActionType, formatters.UserMention(uid), reason)
			count++
			if count >= limit {
				break
			}
		}
		if count == 0 {
			sb.WriteString("Denetim kaydi bulunamadi.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("AuditLog Paginator Sonuclari (%d)", count)).
			SetDescription(sb.String()).
			SetColor(formatters.ColorGold).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	r.Subcommand("admin", "history", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		ch, ok := c.Channels.Cache(ictx.ChannelID())
		if !ok {
			var err error
			ch, err = c.Channels.Fetch(ctx, ictx.ChannelID())
			if err != nil {
				return err
			}
		}
		limit := 10
		if v, ok := ictx.Options().Int("limit"); ok && v > 0 {
			limit = int(v)
		}

		var sb strings.Builder
		count := 0
		for msg, err := range ch.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: limit}) {
			if err != nil {
				return err
			}
			authorName := "unknown"
			if a := msg.Author(); a != nil {
				authorName = a.Username()
			}
			preview := msg.Content()
			if len(preview) > 50 {
				preview = preview[:50] + "..."
			}
			if preview == "" {
				preview = "<embed/attachment>"
			}
			fmt.Fprintf(&sb, "- **%s** (%s): %s\n",
				formatters.EscapeMarkdown(authorName),
				formatters.Timestamp(msg.ID().CreatedAt(), formatters.TimestampRelative),
				formatters.InlineCode(preview))
			count++
			if count >= limit {
				break
			}
		}
		if count == 0 {
			sb.WriteString("Kanalda mesaj bulunamadi.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Mesaj Gecmisi Paginator (%d)", count)).
			SetDescription(sb.String()).
			SetColor(formatters.ColorAqua).
			SetTimestampNow()
		_, err := ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.Subcommand("admin", "pins", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		ch, ok := c.Channels.Cache(ictx.ChannelID())
		if !ok {
			var err error
			ch, err = c.Channels.Fetch(ctx, ictx.ChannelID())
			if err != nil {
				return err
			}
		}
		pins, err := ch.Pins().Fetch(ctx)
		if err != nil {
			return err
		}
		var sb strings.Builder
		limit := min(15, len(pins))
		for i := range limit {
			pm := pins[i]
			fmt.Fprintf(&sb, "- %s (`%s`)\n", pm.URL(), formatters.Timestamp(pm.ID().CreatedAt(), formatters.TimestampRelative))
		}
		if len(pins) > limit {
			fmt.Fprintf(&sb, "\n... ve %d sabit mesaj daha.", len(pins)-limit)
		}
		if sb.Len() == 0 {
			sb.WriteString("Bu kanalda sabitlenmis mesaj yok.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Sabitlenmis Mesajlar (%d)", len(pins))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorBlurple).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.Subcommand("admin", "invites", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		invites, err := g.Invites().FetchAll(ctx)
		if err != nil {
			return err
		}
		var sb strings.Builder
		limit := min(15, len(invites))
		for i := range limit {
			inv := invites[i]
			uses, _ := inv.Uses.Unwrap()
			maxUses, _ := inv.MaxUses.Unwrap()
			chanText := "-"
			if inv.Channel != nil {
				chanText = formatters.ChannelMention(inv.Channel.ID)
			}
			fmt.Fprintf(&sb, "- `discord.gg/%s` | Kanal: %s | Kullanim: `%d/%d`\n", inv.Code, chanText, uses, maxUses)
		}
		if len(invites) > limit {
			fmt.Fprintf(&sb, "\n... ve %d davet daha.", len(invites)-limit)
		}
		if sb.Len() == 0 {
			sb.WriteString("Sunucuda aktif davet bulunamadi.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Sunucu Davetleri (%d)", len(invites))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorGreen).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.Subcommand("admin", "expressions", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		emojisCached, _ := g.Emojis().CacheAll(ctx)
		emojisFetched, _ := g.Emojis().FetchAll(ctx)
		soundsCached, _ := g.Soundboard().CacheAll(ctx)
		soundsFetched, _ := g.Soundboard().FetchAll(ctx)

		var emojiPreview strings.Builder
		for i := range min(10, len(emojisFetched)) {
			em := emojisFetched[i]
			id, _ := em.ID.Get()
			name, _ := em.Name.Get()
			anim, _ := em.Animated.Unwrap()
			emojiPreview.WriteString(formatters.CustomEmoji(name, id, anim) + " ")
		}
		if emojiPreview.Len() == 0 {
			emojiPreview.WriteString("_Yok_")
		}

		var soundPreview strings.Builder
		for i := range min(10, len(soundsFetched)) {
			s := soundsFetched[i]
			fmt.Fprintf(&soundPreview, "- `%s` (ID `%d`, ses %.2f)\n", s.Name, s.SoundID, s.Volume)
		}
		if soundPreview.Len() == 0 {
			soundPreview.WriteString("_Yok_")
		}

		emb := builders.NewEmbed().
			SetTitle("Sunucu Emojileri & Soundboard Sesleri").
			SetColor(formatters.ColorFuchsia).
			AddField("Emoji Sayisi", fmt.Sprintf("Cache: **%d** | REST: **%d**", len(emojisCached), len(emojisFetched)), true).
			AddField("Soundboard Sayisi", fmt.Sprintf("Cache: **%d** | REST: **%d**", len(soundsCached), len(soundsFetched)), true).
			AddField("Ornek Emojiler", emojiPreview.String(), false).
			AddField("Ornek Soundboard Sesleri", soundPreview.String(), false).
			SetTimestampNow()
		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	// Cleanup buttons guarded by RequirePermissionsMiddleware.
	r.MustButton("admin:delrole:{roleID}", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		roleID, ok := ictx.Params.Snowflake("roleID")
		if !ok {
			return errors.New("gecersiz roleID")
		}
		if err := g.Roles().Delete(ctx, roleID, rest.WithReason("discord.go testbot butonla temizlik")); err != nil {
			return err
		}
		_, err = ictx.UpdateBuilder(ctx, builders.NewMessage().
			SetContent(fmt.Sprintf("Test rolu (`%d`) `WithReason` ile silindi.", roleID)).
			AddActionRow(builders.NewActionRow(builders.NewSecondaryButton("admin:delrole:done", "Silindi").SetDisabled(true))), false)
		return err
	}))

	r.MustButton("admin:delchan:{channelID}", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		chID, ok := ictx.Params.Snowflake("channelID")
		if !ok {
			return errors.New("gecersiz channelID")
		}
		if _, err := c.REST.DeleteChannel(ctx, chID, rest.WithReason("discord.go testbot butonla temizlik")); err != nil {
			return err
		}
		upd := builders.NewMessage().
			SetContent(fmt.Sprintf("Test kanali (`%d`) `WithReason` ile silindi.", chID)).
			AddActionRow(builders.NewActionRow(builders.NewSecondaryButton("admin:delchan:done", "Silindi").SetDisabled(true)))
		if chID != ictx.ChannelID() {
			_, err := ictx.UpdateBuilder(ctx, upd, false)
			return err
		}
		// Button was clicked inside the deleted channel itself; avoid failing on UnknownChannel.
		_, _ = ictx.UpdateBuilder(ctx, upd, false)
		return nil
	}))

	r.MustButton("admin:delautomod:{ruleID}", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ruleID, ok := ictx.Params.Snowflake("ruleID")
		if !ok {
			return errors.New("gecersiz ruleID")
		}
		if err := g.AutoMod().Delete(ctx, ruleID, rest.WithReason("discord.go testbot butonla temizlik")); err != nil {
			return err
		}
		_, err = ictx.UpdateBuilder(ctx, builders.NewMessage().
			SetContent(fmt.Sprintf("AutoMod kurali (`%d`) `WithReason` ile silindi.", ruleID)).
			AddActionRow(builders.NewActionRow(builders.NewSecondaryButton("admin:delautomod:done", "Silindi").SetDisabled(true))), false)
		return err
	}))

	r.MustButton("admin:delevent:{eventID}", requireManageGuild(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		eventID, ok := ictx.Params.Snowflake("eventID")
		if !ok {
			return errors.New("gecersiz eventID")
		}
		if err := g.ScheduledEvents().Delete(ctx, eventID, rest.WithReason("discord.go testbot butonla temizlik")); err != nil {
			return err
		}
		_, err = ictx.UpdateBuilder(ctx, builders.NewMessage().
			SetContent(fmt.Sprintf("Planli etkinlik (`%d`) `WithReason` ile silindi.", eventID)).
			AddActionRow(builders.NewActionRow(builders.NewSecondaryButton("admin:delevent:done", "Silindi").SetDisabled(true))), false)
		return err
	}))

	// 2. /voice (Voice Gateway v8 + UDP AEAD Encryption + Opus Silence Frames)
	voiceCmd := builders.NewSlashCommand("voice", "Voice v8 sifreli UDP baglantisi ve Opus sessizlik kareleri testi").
		SetContexts(types.InteractionContextGuild).
		AddSubcommand(
			builders.NewSubcommand("join", "Ses/Sahne kanalina baglan ve 5 Opus sessizlik karesi gonder").
				AddOptions(
					builders.ChannelOption("channel", "Ses kanali (bos = bulundugunuz kanal)").
						AddChannelTypes(types.ChannelTypeGuildVoice, types.ChannelTypeGuildStageVoice).
						SetRequired(false),
				),
			builders.NewSubcommand("silence", "Aktif ses baglantisina 5 sifreli Opus sessizlik karesi gonder"),
			builders.NewSubcommand("status", "Aktif VoiceConnection durumunu ve UDP pingini goster"),
			builders.NewSubcommand("leave", "Ses kanalindan ayril (Op 4)"),
		)

	r.MustCommand(voiceCmd, nil)

	r.Subcommand("voice", "join", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}

		var channelID discord.Snowflake
		if ch, ok := ictx.Options().Channel("channel"); ok && ch != nil {
			channelID = ch.ID()
		} else if m := ictx.Member(); m != nil {
			if vs, ok := m.VoiceState(); ok {
				channelID, _ = vs.ChannelID.Get()
			}
		}
		if channelID == 0 {
			return errors.New("bir ses kanali secin veya komutu kullanmadan once bir ses kanalina girin")
		}

		if err := ictx.DeferReply(ctx, false); err != nil {
			return err
		}

		vc, err := c.JoinVoice(ctx, g.ID(), channelID, discord.JoinVoiceOptions{
			SelfDeaf: true,
			Timeout:  15 * time.Second,
		})
		if err != nil {
			return err
		}

		if err := vc.SetSpeaking(ctx, voice.SpeakingMicrophone); err != nil {
			logger.Warn("voice SetSpeaking baslatilamadi", "err", err)
		}
		silenceErr := vc.SendSilence(ctx, 5)
		_ = vc.SetSpeaking(ctx, voice.SpeakingNone)
		if silenceErr != nil {
			logger.Warn("voice SendSilence uyarisi", "err", silenceErr)
		}

		emb := builders.NewEmbed().
			SetTitle("Voice v8 Baglantisi Kuruldu").
			SetColor(formatters.ColorGreen).
			AddField("Kanal", formatters.ChannelMention(channelID), true).
			AddField("Durum", "`"+vc.Status().String()+"`", true).
			AddField("UDP Ping", vc.Ping().Round(time.Millisecond).String(), true).
			AddField("Sifreleme", "`aead_aes256_gcm_rtpsize` (5 Opus silence gonderildi)", false).
			SetTimestampNow()
		_, err = ictx.EditReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb))
		return err
	})

	r.Subcommand("voice", "silence", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		vc, ok := c.VoiceConnection(g.ID())
		if !ok || vc == nil {
			return errors.New("bu sunucuda aktif ses baglantisi yok; once `/voice join` calistirin")
		}
		if err := vc.SetSpeaking(ctx, voice.SpeakingMicrophone); err != nil {
			return err
		}
		err = vc.SendSilence(ctx, 5)
		_ = vc.SetSpeaking(ctx, voice.SpeakingNone)
		if err != nil {
			return err
		}
		_, err = ictx.ReplyContent(ctx, fmt.Sprintf("5 adet sifreli Opus sessizlik karesi gonderildi (durum: `%s`, ping: `%s`).", vc.Status().String(), vc.Ping().Round(time.Millisecond)), true)
		return err
	})

	r.Subcommand("voice", "status", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		vc, ok := c.VoiceConnection(g.ID())
		if !ok || vc == nil {
			_, err = ictx.ReplyContent(ictx.Context(), "Bu sunucuda aktif bir ses baglantisi yok.", true)
			return err
		}
		emb := builders.NewEmbed().
			SetTitle("Voice v8 Baglanti Durumu").
			SetColor(formatters.ColorBlurple).
			AddField("Durum", "`"+vc.Status().String()+"`", true).
			AddField("UDP Ping", vc.Ping().Round(time.Millisecond).String(), true).
			SetTimestampNow()
		if vcErr := vc.Err(); vcErr != nil {
			emb.AddField("Son Hata", "`"+vcErr.Error()+"`", false)
		}
		_, err = ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), true, false)
		return err
	})

	r.Subcommand("voice", "leave", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		if err := c.LeaveVoice(ctx, g.ID()); err != nil {
			return err
		}
		_, err = ictx.ReplyContent(ctx, "Ses kanalindan ayrilindi (Gateway Op 4).", false)
		return err
	})
}
