package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/types"
)

func registerCoreRoutes(r *discord.Router, c *discord.Client, _ BotConfig, tel *BotTelemetry, logger *slog.Logger) {
	// Global telemetry + structured access logger middleware.
	r.Use(func(next discord.HandlerFunc) discord.HandlerFunc {
		return func(ictx *discord.InteractionContext) error {
			start := time.Now()
			err := next(ictx)
			uid := discord.Snowflake(0)
			if u := ictx.User(); u != nil {
				uid = u.ID()
			}
			logger.Info("Router interaction",
				"type", ictx.Type(),
				"command", ictx.CommandName(),
				"custom_id", ictx.CustomID(),
				"user_id", uid,
				"duration", time.Since(start).Round(time.Microsecond),
				"err", err,
			)
			return err
		}
	})

	// Global error hook formatting typed APIError, permissions, cooldowns, and panics.
	r.OnError(func(ictx *discord.InteractionContext, err error) {
		if ictx == nil || ictx.Interaction == nil || err == nil {
			return
		}
		var (
			title = "Islem Hatasi"
			color = formatters.ColorRed
			desc  strings.Builder
		)

		var apiErr *types.APIError
		switch {
		case errors.Is(err, discord.ErrCooldownActive):
			title = "Bekleme Suresi (CooldownMiddleware)"
			color = formatters.ColorYellow
			desc.WriteString(err.Error())

		case errors.Is(err, discord.ErrMissingPermissions):
			title = "Yetersiz Yetki (RequirePermissionsMiddleware)"
			color = formatters.ColorOrange
			desc.WriteString(err.Error())

		case errors.As(err, &apiErr):
			title = fmt.Sprintf("Discord REST API Hatasi (%d)", apiErr.HTTPStatus)
			fmt.Fprintf(&desc, "**Kod:** `%d`\n**Mesaj:** %s\n", apiErr.Code, apiErr.Message)
			if errors.Is(err, types.ErrCodeMissingPermissions) {
				desc.WriteString("`errors.Is(..., types.ErrCodeMissingPermissions)` = **true**\n")
			}
			if errors.Is(err, types.ErrCodeMissingAccess) {
				desc.WriteString("`errors.Is(..., types.ErrCodeMissingAccess)` = **true**\n")
			}
			if flat := apiErr.FlattenErrors(); len(flat) > 0 {
				desc.WriteString("**Alan Hatalari (`FlattenErrors`):**\n")
				for _, f := range flat {
					fmt.Fprintf(&desc, "- `%s`\n", f)
				}
			}

		default:
			desc.WriteString(fmt.Sprintf("`%v`", err))
		}

		msg := builders.NewMessage().
			AddEmbeds(
				builders.NewEmbed().
					SetTitle(title).
					SetDescription(desc.String()).
					SetColor(color).
					SetTimestampNow(),
			).
			SetEphemeral(true)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		switch {
		case !ictx.IsAcknowledged():
			_, _ = ictx.ReplyBuilder(ctx, msg, true, false)
		case ictx.IsDeferred():
			_, _ = ictx.EditReplyBuilder(ctx, msg)
		default:
			_, _ = ictx.FollowUpBuilder(ctx, msg, true)
		}
	})

	// 1. /ping (CooldownMiddleware + DeferReply + EditReplyBuilder + Snowflake timestamp)
	pingCooldown := discord.CooldownMiddleware(3 * time.Second)
	pingCmd := builders.NewSlashCommand("ping", "Gateway, REST ve Application ID gecikme olcumu").
		SetDescriptionLocalization(types.LocaleTurkish, "Gateway, REST ve Application ID gecikme olcumu")

	r.MustCommand(pingCmd, pingCooldown(func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		started := time.Now()
		if err := ictx.DeferReply(ctx, false); err != nil {
			return err
		}
		restDelay := time.Since(started).Round(time.Millisecond)
		created := ictx.ID().CreatedAt()

		emb := builders.NewEmbed().
			SetTitle("Pong! discord.go Canli Olcum").
			SetColor(formatters.ColorGreen).
			AddField("Gateway Ping", c.Ping().Round(time.Millisecond).String(), true).
			AddField("REST Defer RTT", restDelay.String(), true).
			AddField("Application ID", fmt.Sprintf("`%d`", c.ApplicationID()), true).
			AddField("Etkilesim Zamani", formatters.Timestamp(created, formatters.TimestampRelative), true).
			AddField("Shard ID", fmt.Sprintf("`%d`", ictx.ShardID), true).
			AddField("Cooldown", "3s (`CooldownMiddleware`)", true).
			SetTimestampNow()

		_, err := ictx.EditReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb))
		return err
	}))

	// 2. /stats + stats:refresh button (Metrics Recorder + Runtime + Cache counts)
	statsCmd := builders.NewSlashCommand("stats", "Canli telemetri, bellek ve onbellek istatistikleri").
		SetDescriptionLocalization(types.LocaleTurkish, "Canli telemetri, bellek ve onbellek istatistikleri")

	r.MustCommand(statsCmd, func(ictx *discord.InteractionContext) error {
		_, err := ictx.ReplyBuilder(ictx.Context(), buildStatsMessage(c, tel), false, false)
		return err
	})

	r.MustButton("stats:refresh", func(ictx *discord.InteractionContext) error {
		_, err := ictx.UpdateBuilder(ictx.Context(), buildStatsMessage(c, tel), false)
		return err
	})

	// 3. /cache (Subcommands testing O(1) secondary indexes and Op 8 Member Chunking)
	cacheCmd := builders.NewSlashCommand("cache", "Onbellek indeksleri ve Gateway Op 8 uye sorgulama testleri").
		SetContexts(types.InteractionContextGuild).
		AddSubcommand(
			builders.NewSubcommand("guild", "Sunucu snapshot ve tum indeks sayaclari"),
			builders.NewSubcommand("roles", "Onbellekteki sunucu rolleri (O(1) indeks)"),
			builders.NewSubcommand("channels", "Onbellekteki kanallar ve turleri (O(1) indeks)"),
			builders.NewSubcommand("members", "Onbellekteki uyeler, durum ve ses bilgisi"),
			builders.NewSubcommand("chunk", "Gateway Op 8 RequestGuildMembers canli testi").
				AddOptions(
					builders.StringOption("query", "Kullanici adi oneki (bos = tum uyeler)").SetRequired(false),
					builders.IntegerOption("limit", "Istenen max uye sayisi (1-50)").SetMinValue(1).SetMaxValue(50).SetRequired(false),
				),
		)

	r.MustCommand(cacheCmd, nil)

	r.Subcommand("cache", "guild", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ctx := ictx.Context()
		latest, hasLatest := g.Latest()
		roles, _ := g.Roles().CacheAll(ctx)
		channels, _ := g.Channels().CacheAll(ctx)
		members, _ := g.Members().CacheAll(ctx)
		emojis, _ := g.Emojis().CacheAll(ctx)
		events, _ := g.ScheduledEvents().CacheAll(ctx)
		sounds, _ := g.Soundboard().CacheAll(ctx)

		name := g.Name()
		if hasLatest && latest != nil {
			name = latest.Name()
		}

		emb := builders.NewEmbed().
			SetTitle("Sunucu Onbellek Raporu: "+name).
			SetColor(formatters.ColorBlurple).
			AddField("Sunucu ID", fmt.Sprintf("`%d`", g.ID()), true).
			AddField("Sahip", formatters.UserMention(g.OwnerID()), true).
			AddField("Latest() Eslesmesi", fmt.Sprintf("%t", hasLatest), true).
			AddField("Roller", fmt.Sprintf("%d", len(roles)), true).
			AddField("Kanallar", fmt.Sprintf("%d", len(channels)), true).
			AddField("Uyeler", fmt.Sprintf("%d", len(members)), true).
			AddField("Emojiler", fmt.Sprintf("%d", len(emojis)), true).
			AddField("Etkinlikler", fmt.Sprintf("%d", len(events)), true).
			AddField("Soundboard", fmt.Sprintf("%d", len(sounds)), true).
			SetTimestampNow()
		if icon := g.IconURL(&discord.CDNOptions{Size: 256}); icon != "" {
			emb.SetThumbnail(icon)
		}

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.Subcommand("cache", "roles", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ctx := ictx.Context()
		roles, err := g.Roles().CacheAll(ctx)
		if err != nil {
			return err
		}
		slices.SortFunc(roles, func(a, b types.RoleData) int {
			return cmp.Compare(b.Position, a.Position)
		})

		var sb strings.Builder
		limit := min(20, len(roles))
		for i := range limit {
			rl := roles[i]
			fmt.Fprintf(&sb, "`#%02d` %s (`#%06X`, pozisyon `%d`)\n", i+1, formatters.RoleMention(rl.ID), rl.Color, rl.Position)
		}
		if len(roles) > limit {
			fmt.Fprintf(&sb, "\n... ve %d rol daha.", len(roles)-limit)
		}
		if sb.Len() == 0 {
			sb.WriteString("Onbellekte rol yok.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Onbellekteki Roller (%d)", len(roles))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorPurple).
			SetTimestampNow()

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	r.Subcommand("cache", "channels", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ctx := ictx.Context()
		channels, err := g.Channels().CacheAll(ctx)
		if err != nil {
			return err
		}
		var sb strings.Builder
		limit := min(25, len(channels))
		for i := range limit {
			ch := channels[i]
			fmt.Fprintf(&sb, "- %s (`%s`, tip `%d`)\n", ch.Mention(), ch.Name(), ch.Type())
		}
		if len(channels) > limit {
			fmt.Fprintf(&sb, "\n... ve %d kanal daha.", len(channels)-limit)
		}
		if sb.Len() == 0 {
			sb.WriteString("Onbellekte kanal yok.")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Onbellekteki Kanallar (%d)", len(channels))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorAqua).
			SetTimestampNow()

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.Subcommand("cache", "members", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ctx := ictx.Context()
		members, err := g.Members().CacheAll(ctx)
		if err != nil {
			return err
		}
		var sb strings.Builder
		limit := min(20, len(members))
		for i := range limit {
			m := members[i]
			status := "offline/unknown"
			if p, ok := m.Presence(); ok && p.Status != "" {
				status = string(p.Status)
			}
			voiceInfo := "-"
			if vs, ok := m.VoiceState(); ok {
				if cid, hasCh := vs.ChannelID.Get(); hasCh && cid != 0 {
					voiceInfo = formatters.ChannelMention(cid)
				}
			}
			fmt.Fprintf(&sb, "- %s | Durum: `%s` | Ses: %s\n", m.Mention(), status, voiceInfo)
		}
		if len(members) > limit {
			fmt.Fprintf(&sb, "\n... ve %d uye daha.", len(members)-limit)
		}
		if sb.Len() == 0 {
			sb.WriteString("Onbellekte uye yok (IntentGuildMembers acik mi?).")
		}

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Onbellekteki Uyeler (%d)", len(members))).
			SetDescription(sb.String()).
			SetColor(formatters.ColorGold).
			SetTimestampNow()

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	r.Subcommand("cache", "chunk", func(ictx *discord.InteractionContext) error {
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		ctx := ictx.Context()
		if err := ictx.DeferReply(ctx, false); err != nil {
			return err
		}
		opts := ictx.Options()
		query, _ := opts.String("query")
		limitVal, ok := opts.Int("limit")
		limit := 25
		if ok && limitVal > 0 {
			limit = int(limitVal)
		}

		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		res, err := g.RequestMembers(reqCtx, discord.MemberChunkRequest{
			Query:     query,
			Limit:     limit,
			Presences: true,
		})
		if err != nil {
			return err
		}

		var sb strings.Builder
		sample := min(15, len(res.Members))
		for i := range sample {
			m := res.Members[i]
			fmt.Fprintf(&sb, "- **%s** (`%d`)\n", formatters.EscapeMarkdown(m.DisplayName()), m.UserID())
		}
		if len(res.Members) > sample {
			fmt.Fprintf(&sb, "... ve %d uye daha.\n", len(res.Members)-sample)
		}
		if sb.Len() == 0 {
			sb.WriteString("Eslesen uye bulunamadi.")
		}

		emb := builders.NewEmbed().
			SetTitle("Gateway Op 8 Member Chunking Sonucu").
			SetDescription(sb.String()).
			SetColor(formatters.ColorGreen).
			AddField("Alinan Parca (Chunk)", fmt.Sprintf("%d", res.ChunksReceived), true).
			AddField("Gelen Uye", fmt.Sprintf("%d", len(res.Members)), true).
			AddField("Presence", fmt.Sprintf("%d", len(res.Presences)), true).
			SetTimestampNow()

		_, err = ictx.EditReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb))
		return err
	})

	// 4. /presence (PresenceBuilder + ActivityBuilder + Op 3 SetPresence)
	presenceCmd := builders.NewSlashCommand("presence", "Bot durumunu ve aktivitesini guncelle (Gateway Op 3)").
		AddOptions(
			builders.StringOption("status", "Cevrimici durumu").SetRequired(true).
				AddChoice("Online", string(types.PresenceStatusOnline)).
				AddChoice("Idle (Bosta)", string(types.PresenceStatusIdle)).
				AddChoice("DND (Rahatsiz Etmeyin)", string(types.PresenceStatusDND)).
				AddChoice("Invisible (Gorunmez)", string(types.PresenceStatusInvisible)),
			builders.StringOption("type", "Aktivite turu").SetRequired(true).
				AddChoice("Playing (Oynuyor)", "playing").
				AddChoice("Watching (Izliyor)", "watching").
				AddChoice("Listening (Dinliyor)", "listening").
				AddChoice("Competing (Yarisiyor)", "competing").
				AddChoice("Custom (Ozel Durum)", "custom"),
			builders.StringOption("text", "Goruntulenecek aktivite metni").SetRequired(true).SetMinLength(1).SetMaxLength(128),
		)

	r.MustCommand(presenceCmd, func(ictx *discord.InteractionContext) error {
		opts := ictx.Options()
		statusStr, _ := opts.String("status")
		actType, _ := opts.String("type")
		text, _ := opts.String("text")

		var act *builders.ActivityBuilder
		switch actType {
		case "watching":
			act = builders.NewWatchingActivity(text)
		case "listening":
			act = builders.NewListeningActivity(text)
		case "competing":
			act = builders.NewCompetingActivity(text)
		case "custom":
			act = builders.NewCustomStatus(text)
		default:
			act = builders.NewPlayingActivity(text)
		}

		payload := builders.NewPresence().
			SetStatus(types.PresenceStatus(statusStr)).
			AddActivities(act).
			Build()

		if err := c.SetPresence(ictx.Context(), payload); err != nil {
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("Gateway Op 3 Presence Guncellendi").
			SetColor(formatters.ColorGreen).
			AddField("Durum", "`"+statusStr+"`", true).
			AddField("Tur", "`"+actType+"`", true).
			AddField("Metin", formatters.EscapeMarkdown(text), false).
			SetTimestampNow()
		_, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), true, false)
		return err
	})

	// 5. /format (Markdown, Escapers, Hex Colors, Dynamic Timestamps)
	formatCmd := builders.NewSlashCommand("format", "formatters paketi canli gosterimi").
		AddOptions(
			builders.StringOption("text", "Bicimlendirilecek ornek metin").SetRequired(true).SetMaxLength(150),
			builders.StringOption("hex_color", "Opsiyonel 6 haneli hex renk (#5865F2 gibi)").SetRequired(false).SetMaxLength(10),
		)

	r.MustCommand(formatCmd, func(ictx *discord.InteractionContext) error {
		opts := ictx.Options()
		text, _ := opts.String("text")
		color := formatters.ColorBlurple
		if rawHex, ok := opts.String("hex_color"); ok && strings.TrimSpace(rawHex) != "" {
			parsed, err := formatters.ParseHexColor(rawHex)
			if err != nil {
				return err
			}
			color = parsed
		}

		now := time.Now()
		var uid discord.Snowflake
		if u := ictx.User(); u != nil {
			uid = u.ID()
		}

		var desc strings.Builder
		desc.WriteString(formatters.Heading("Markdown Yardimcilari", 3) + "\n")
		desc.WriteString("Bold: " + formatters.Bold(text) + "\n")
		desc.WriteString("Italic: " + formatters.Italic(text) + "\n")
		desc.WriteString("Underline: " + formatters.Underline(text) + "\n")
		desc.WriteString("Strikethrough: " + formatters.Strikethrough(text) + "\n")
		desc.WriteString("Spoiler: " + formatters.Spoiler(text) + "\n")
		desc.WriteString("InlineCode: " + formatters.InlineCode(formatters.EscapeInlineCode(text)) + "\n")
		desc.WriteString("Escaped: " + formatters.EscapeMarkdown(text) + "\n")
		desc.WriteString("Link: " + formatters.Hyperlink("discord.go", "https://go.dev", "Go 1.27") + "\n")
		desc.WriteString(formatters.Quote("Quote ornegi: "+text) + "\n")
		desc.WriteString(formatters.Subtext("Bu bir Subtext satiridir (-#)") + "\n\n")
		desc.WriteString(formatters.Heading("Zaman Damgalari & Mention", 3) + "\n")
		desc.WriteString("Short Time: " + formatters.Timestamp(now, formatters.TimestampShortTime) + "\n")
		desc.WriteString("Long DateTime: " + formatters.Timestamp(now, formatters.TimestampLongDateTime) + "\n")
		desc.WriteString("Relative: " + formatters.Timestamp(now.Add(-5*time.Minute), formatters.TimestampRelative) + "\n")
		desc.WriteString("User/Channel: " + formatters.UserMention(uid) + " in " + formatters.ChannelMention(ictx.ChannelID()))

		emb := builders.NewEmbed().
			SetTitle(fmt.Sprintf("Formatters Onizleme (#%06X)", color)).
			SetDescription(desc.String()).
			SetColor(color).
			SetTimestampNow()

		_, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	// 6. /permissions (Guild & Channel Overwrite Permission Calculator)
	permsCmd := builders.NewSlashCommand("permissions", "Uyenin sunucu ve kanal bazli etkin izinlerini hesapla").
		SetContexts(types.InteractionContextGuild).
		AddOptions(
			builders.UserOption("user", "Kontrol edilecek uye (bos = kendiniz)").SetRequired(false),
			builders.ChannelOption("channel", "Kanal bazli overwrite hesabi (bos = mevcut kanal)").SetRequired(false),
		)

	r.MustCommand(permsCmd, func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		g, err := requireGuild(c, ictx)
		if err != nil {
			return err
		}
		opts := ictx.Options()

		var targetMember *discord.Member
		if m, ok := opts.Member("user"); ok && m != nil {
			targetMember = m
		} else if uid, ok := opts.Snowflake("user"); ok {
			fetched, err := g.Members().Fetch(ctx, uid)
			if err != nil {
				return err
			}
			targetMember = fetched
		} else if invoker := ictx.Member(); invoker != nil {
			targetMember = invoker
		}
		if targetMember == nil {
			return errors.New("hedef uye cozumlenemedi")
		}

		// Ensure cached member has full roles for guild/channel calculation.
		if cached, ok := g.Members().Cache(targetMember.UserID()); ok && !cached.IsPartial() {
			targetMember = cached
		} else if fetched, err := g.Members().Fetch(ctx, targetMember.UserID()); err == nil {
			targetMember = fetched
		}

		var targetChan *discord.Channel
		if ch, ok := opts.Channel("channel"); ok && ch != nil {
			if full, ok := c.Channels.Cache(ch.ID()); ok {
				targetChan = full
			} else if full, err := c.Channels.Fetch(ctx, ch.ID()); err == nil {
				targetChan = full
			} else {
				targetChan = ch
			}
		} else {
			if full, ok := c.Channels.Cache(ictx.ChannelID()); ok {
				targetChan = full
			} else if full, err := c.Channels.Fetch(ctx, ictx.ChannelID()); err == nil {
				targetChan = full
			}
		}

		guildPerms, err := targetMember.Permissions(ctx)
		if err != nil {
			return err
		}

		chanPerms := guildPerms
		chanName := "Bilinmiyor"
		if targetChan != nil {
			chanName = targetChan.Mention()
			if cp, err := targetChan.PermissionsFor(ctx, targetMember.UserID()); err == nil {
				chanPerms = cp
			}
		}

		guildNames := formatPermSummary(guildPerms, 18)
		chanNames := formatPermSummary(chanPerms, 18)

		emb := builders.NewEmbed().
			SetTitle("Izin Hesaplama Raporu: "+targetMember.DisplayName()).
			SetColor(formatters.ColorGold).
			AddField("Hedef Uye", targetMember.Mention(), true).
			AddField("Hedef Kanal", chanName, true).
			AddField("Sunucu Bitmask", fmt.Sprintf("`0x%X` (`Administrator=%t`)", uint64(guildPerms), guildPerms.Has(bitfield.PermissionAdministrator)), true).
			AddField(fmt.Sprintf("Sunucu Izinleri (%d)", len(guildPerms.Names())), guildNames, false).
			AddField(fmt.Sprintf("Kanal Etkin Izinleri (%d)", len(chanPerms.Names())), chanNames, false).
			SetTimestampNow()

		_, err = ictx.ReplyBuilder(ctx, builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll()), false, false)
		return err
	})

	// 7. /file (Multipart File Upload + AllowedMentions SuppressAll)
	fileCmd := builders.NewSlashCommand("file", "Multipart dosya eki ile canli tanilama raporu gonder")
	r.MustCommand(fileCmd, func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		report := map[string]any{
			"library":         "github.com/discordgox/discord.go",
			"version":         discord.Version,
			"api_version":     discord.APIVersion,
			"go_version":      runtime.Version(),
			"application_id":  c.ApplicationID(),
			"gateway_ping_ms": c.Ping().Milliseconds(),
			"uptime":          time.Since(tel.StartedAt).Round(time.Second).String(),
			"rest_requests":   tel.RESTRequests.Load(),
			"gateway_events":  tel.GatewayEvents.Load(),
			"top_events":      tel.TopEvents(10),
		}
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}

		msg := builders.NewMessage().
			SetContent("Ekli JSON dosyasi `MessageBuilder.AddFile` ve `AllowedMentionsBuilder.SuppressAll` ile uretildi.").
			AddFile("discordgo-diagnostics.json", raw).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll())

		_, err = ictx.ReplyBuilder(ctx, msg, false, false)
		return err
	})

	// 8. /panic (Intentional Router Panic -> RecoverMiddleware + OnError Verification)
	panicCmd := builders.NewSlashCommand("panic", "RecoverMiddleware izolasyonunu test etmek icin kasitli panik uretir")
	r.MustCommand(panicCmd, func(_ *discord.InteractionContext) error {
		panic("testbot: intentional router panic")
	})
}

func buildStatsMessage(c *discord.Client, tel *BotTelemetry) *builders.MessageBuilder {
	ctx := context.Background()
	guildsN, _ := c.State.Guilds.Len(ctx)
	channelsN, _ := c.State.Channels.Len(ctx)
	usersN, _ := c.State.Users.Len(ctx)

	hits := tel.CacheHits.Load()
	misses := tel.CacheMisses.Load()
	totalCache := hits + misses
	hitPct := 0.0
	if totalCache > 0 {
		hitPct = float64(hits) * 100 / float64(totalCache)
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	lastRoute, lastStatus := tel.LastREST()
	if lastRoute == "" {
		lastRoute = "-"
	}

	top := tel.TopEvents(5)
	var topSB strings.Builder
	for _, item := range top {
		fmt.Fprintf(&topSB, "- `%s`: **%d**\n", item.Name, item.Count)
	}
	if topSB.Len() == 0 {
		topSB.WriteString("Henuz olay kaydedilmedi.")
	}

	emb := builders.NewEmbed().
		SetTitle("discord.go Canli Telemetri & Runtime Istatistikleri").
		SetColor(formatters.ColorBlurple).
		AddField("Calisma Suresi", time.Since(tel.StartedAt).Round(time.Second).String(), true).
		AddField("Gateway Ping", c.Ping().Round(time.Millisecond).String(), true).
		AddField("Runtime", fmt.Sprintf("%s | %d goroutine | %.1f MB", runtime.Version(), runtime.NumGoroutine(), float64(mem.Alloc)/1024/1024), true).
		AddField("REST", fmt.Sprintf("Istek: **%d**\nHata: **%d**\n429 RateLimit: **%d**\nSon: `%s` (%d)",
			tel.RESTRequests.Load(), tel.RESTErrors.Load(), tel.RateLimits.Load(), lastRoute, lastStatus), true).
		AddField("Gateway", fmt.Sprintf("Event: **%d**\nHeartbeat: **%d**\nReconnect: **%d**\nPanik Kurtarma: **%d**",
			tel.GatewayEvents.Load(), tel.Heartbeats.Load(), tel.Reconnects.Load(), tel.PanicsRecovered.Load()), true).
		AddField("Onbellek & Sweeper", fmt.Sprintf("Guild: **%d** | Kanal: **%d** | Uye/User: **%d**\nHit/Miss: **%d/%d** (%.1f%%)\nSweep: **%d** (%d silindi)",
			guildsN, channelsN, usersN, hits, misses, hitPct, tel.SweepRuns.Load(), tel.SweepEvicted.Load()), true).
		AddField("En Sik Gateway Olaylari", topSB.String(), false).
		SetTimestampNow()

	row := builders.NewActionRow(
		builders.NewPrimaryButton("stats:refresh", "Yenile"),
	)

	return builders.NewMessage().
		AddEmbeds(emb).
		AddActionRow(row)
}

func requireGuild(c *discord.Client, ictx *discord.InteractionContext) (*discord.Guild, error) {
	gid, ok := ictx.GuildID()
	if !ok || gid == 0 {
		return nil, errors.New("bu komut yalnizca bir Discord sunucusu icinde calisir")
	}
	if g, cached := c.Guilds.Cache(gid); cached {
		return g, nil
	}
	return c.Guilds.Fetch(ictx.Context(), gid)
}

func formatPermSummary(perms discord.Permissions, maxItems int) string {
	names := perms.Names()
	if len(names) == 0 {
		return "_Izin yok_"
	}
	if len(names) <= maxItems {
		return "`" + strings.Join(names, "`, `") + "`"
	}
	return fmt.Sprintf("`%s` ... (+%d daha)", strings.Join(names[:maxItems], "`, `"), len(names)-maxItems)
}
