package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	discord "github.com/discordgox/discord.go"
	"github.com/discordgox/discord.go/builders"
	"github.com/discordgox/discord.go/collectors"
	"github.com/discordgox/discord.go/formatters"
	"github.com/discordgox/discord.go/rest"
)

func registerEvents(c *discord.Client, cfg BotConfig, tel *BotTelemetry, logger *slog.Logger) {
	sendLog := func(ctx context.Context, title, desc string, color int) {
		if cfg.LogChannelID == 0 {
			return
		}
		emb := builders.NewEmbed().
			SetTitle(title).
			SetDescription(desc).
			SetColor(color).
			SetTimestampNow()
		msg := builders.NewMessage().
			AddEmbeds(emb).
			SetAllowedMentions(builders.NewAllowedMentions().SuppressAll())
		if _, err := c.Messages.SendBuilder(ctx, cfg.LogChannelID, msg); err != nil {
			logger.Warn("log kanalina mesaj gonderilemedi", "channel_id", cfg.LogChannelID, "err", err)
		}
	}

	c.OnReady(func(e *discord.ReadyEvent) {
		tag := "unknown"
		var userID discord.Snowflake
		if e.User != nil {
			tag = e.User.Username()
			userID = e.User.ID()
		}
		logger.Info("Gateway READY",
			"shard_id", e.ShardID,
			"bot_user", tag,
			"bot_id", userID,
			"app_id", e.ApplicationID,
			"client_app_id", c.ApplicationID(),
			"guilds", len(e.Guilds),
			"session_id", e.SessionID,
			"resume_url", e.ResumeGatewayURL,
		)
	})

	c.OnResumed(func(e *discord.ResumedEvent) {
		logger.Info("Gateway RESUMED", "shard_id", e.ShardID, "trace", e.Trace)
		sendLog(context.Background(), "Gateway Oturumu Kurtarildi (RESUMED)", fmt.Sprintf("Shard `%d` basariyla resume edildi.", e.ShardID), formatters.ColorGreen)
	})

	c.OnGuildCreate(func(e *discord.GuildCreateEvent) {
		if e.Guild == nil {
			return
		}
		ctx := context.Background()
		roles, _ := e.Roles().CacheAll(ctx)
		channels, _ := e.Channels().CacheAll(ctx)
		members, _ := e.Members().CacheAll(ctx)
		emojis, _ := e.Emojis().CacheAll(ctx)
		events, _ := e.ScheduledEvents().CacheAll(ctx)
		sounds, _ := e.Soundboard().CacheAll(ctx)

		logger.Info("Sunucu onbellege islendi (GUILD_CREATE)",
			"shard_id", e.ShardID,
			"guild_id", e.ID(),
			"name", e.Name(),
			"roles", len(roles),
			"channels", len(channels),
			"members", len(members),
			"emojis", len(emojis),
			"scheduled_events", len(events),
			"soundboard_sounds", len(sounds),
		)
	})

	c.OnGuildUpdate(func(e *discord.GuildUpdateEvent) {
		beforeName := "<uncached>"
		if e.Before != nil {
			beforeName = e.Before.Name()
		}
		afterName := "<unknown>"
		if e.After != nil {
			afterName = e.After.Name()
		}
		logger.Info("Sunucu guncellendi", "before", beforeName, "after", afterName)
		if beforeName != afterName {
			sendLog(context.Background(), "Sunucu Guncellendi", fmt.Sprintf("Ad degisti: `%s` -> `%s`", beforeName, afterName), formatters.ColorBlue)
		}
	})

	c.OnMessageCreate(func(e *discord.MessageCreateEvent) {
		if e.Message == nil {
			return
		}
		author := e.Author()
		if author == nil || author.Bot() {
			return
		}

		content := strings.TrimSpace(e.Content())
		if content == "" {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		switch {
		case content == "!ping":
			created := e.ID().CreatedAt()
			msgDelay := time.Since(created).Round(time.Millisecond)
			emb := builders.NewEmbed().
				SetTitle("Pong! (Prefix / MessageCreateEvent)").
				SetColor(formatters.ColorBlurple).
				AddField("Gateway Ping", c.Ping().Round(time.Millisecond).String(), true).
				AddField("Mesaj Gecikmesi", msgDelay.String(), true).
				AddField("Islenen Event", fmt.Sprintf("%d", tel.GatewayEvents.Load()), true).
				AddField("Zaman Damgasi", formatters.Timestamp(created, formatters.TimestampRelative), true).
				SetFooter("discord.go testbot", "")
			if _, err := e.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb)); err != nil {
				logger.Warn("!ping yanit hatasi", "err", err)
			}
			_ = e.React(ctx, "🏓")

		case content == "!react":
			ch, err := e.Channel(ctx)
			if err != nil {
				logger.Warn("!react kanal bulunamadi", "err", err)
				return
			}
			prompt, err := ch.SendContent(ctx, "15 saniye icinde asagidaki tepkilerden birine tiklayin (`AwaitReaction` testi):")
			if err != nil {
				logger.Warn("!react gonderim hatasi", "err", err)
				return
			}
			_ = prompt.React(ctx, "✅")
			_ = prompt.React(ctx, "❌")

			authorID := author.ID()
			ev, err := prompt.AwaitReaction(ctx, collectors.Options[*discord.ReactionAddEvent]{
				Timeout: 15 * time.Second,
				Filter: func(re *discord.ReactionAddEvent) bool {
					return re != nil && re.UserID == authorID
				},
			})
			if err != nil {
				if errors.Is(err, collectors.ErrTimeout) {
					_, _ = prompt.EditContent(context.Background(), "Sure doldu! 15 saniye icinde tepki secilmedi.")
					return
				}
				_, _ = prompt.EditContent(context.Background(), fmt.Sprintf("Tepki beklenirken hata: `%v`", err))
				return
			}
			emojiName, _ := ev.Emoji.Name.Get()
			_, _ = prompt.EditContent(context.Background(), fmt.Sprintf("%s kullanicisi %s tepkisini secti!", author.Mention(), emojiName))

		case strings.HasPrefix(content, "!thread"):
			title := strings.TrimSpace(strings.TrimPrefix(content, "!thread"))
			if title == "" {
				title = fmt.Sprintf("Test Thread (%s)", author.Username())
			}
			th, err := e.StartThread(ctx, rest.StartThreadParams{
				Name: title,
			}, rest.WithReason("discord.go testbot !thread komutu"))
			if err != nil {
				_, _ = e.ReplyContent(ctx, fmt.Sprintf("Thread baslatilamadi: `%v`", err))
				return
			}
			_, _ = th.SendContent(ctx, fmt.Sprintf("Merhaba %s! Bu alt baslik `Message.StartThread` + `Channel.SendContent` ile acildi.", author.Mention()))

		case content == "!panic-event":
			_, _ = e.ReplyContent(ctx, "Event handler icinde kasitli `panic` tetikleniyor... Botun ayakta kaldigini loglardan ve `/stats` komutundan dogrulayabilirsiniz.")
			panic("testbot: intentional event handler panic")
		}
	})

	c.OnMessageUpdate(func(e *discord.MessageUpdateEvent) {
		before := "<uncached>"
		if e.Before != nil {
			before = e.Before.Content()
		}
		after := "<partial>"
		var msgID discord.Snowflake
		if e.After != nil {
			msgID = e.After.ID()
			after = e.After.Content()
		}
		logger.Debug("Mesaj guncellendi", "message_id", msgID, "before_len", len(before), "after_len", len(after))
	})

	c.OnMessageDelete(func(e *discord.MessageDeleteEvent) {
		cached := e.Message != nil
		logger.Debug("Mesaj silindi", "message_id", e.ID, "channel_id", e.ChannelID, "cached_snapshot", cached)
	})

	c.OnReactionAdd(func(e *discord.ReactionAddEvent) {
		name, _ := e.Emoji.Name.Get()
		logger.Debug("Tepki eklendi", "user_id", e.UserID, "message_id", e.MessageID, "emoji", name, "burst", e.Burst)
	})

	c.OnReactionRemove(func(e *discord.ReactionRemoveEvent) {
		name, _ := e.Emoji.Name.Get()
		logger.Debug("Tepki kaldirildi", "user_id", e.UserID, "message_id", e.MessageID, "emoji", name)
	})

	c.OnMemberAdd(func(e *discord.MemberAddEvent) {
		if e.Member == nil {
			return
		}
		logger.Info("Uye katildi", "guild_id", e.GuildID(), "user_id", e.UserID(), "name", e.DisplayName())
		sendLog(context.Background(), "Yeni Uye Katildi", fmt.Sprintf("%s (`%d`) sunucuya katildi.", e.Mention(), e.UserID()), formatters.ColorGreen)
	})

	c.OnMemberUpdate(func(e *discord.MemberUpdateEvent) {
		if e.After == nil {
			return
		}
		logger.Debug("Uye guncellendi", "guild_id", e.After.GuildID(), "user_id", e.After.UserID(), "has_before", e.Before != nil)
	})

	c.OnMemberRemove(func(e *discord.MemberRemoveEvent) {
		tag := "unknown"
		var uid discord.Snowflake
		if e.User != nil {
			tag = e.User.Username()
			uid = e.User.ID()
		}
		logger.Info("Uye ayrildi/cikarildi", "guild_id", e.GuildID, "user_id", uid, "username", tag, "was_cached", e.Before != nil)
		sendLog(context.Background(), "Uye Ayrildi", fmt.Sprintf("**%s** (`%d`) sunucudan ayrildi.", formatters.EscapeMarkdown(tag), uid), formatters.ColorOrange)
	})

	c.OnRoleCreate(func(e *discord.RoleCreateEvent) {
		logger.Info("Rol olusturuldu", "guild_id", e.GuildID, "role_id", e.Role.ID, "name", e.Role.Name)
	})

	c.OnRoleUpdate(func(e *discord.RoleUpdateEvent) {
		logger.Debug("Rol guncellendi", "guild_id", e.GuildID, "role_id", e.After.ID, "name", e.After.Name, "has_before", e.Before != nil)
	})

	c.OnRoleDelete(func(e *discord.RoleDeleteEvent) {
		name := "<uncached>"
		if e.Before != nil {
			name = e.Before.Name
		}
		logger.Info("Rol silindi", "guild_id", e.GuildID, "role_id", e.RoleID, "name", name)
	})

	c.OnVoiceStateUpdate(func(e *discord.VoiceStateUpdateEvent) {
		gid := e.After.GuildID.ValueOr(0)
		beforeCh := discord.Snowflake(0)
		if e.Before != nil {
			beforeCh, _ = e.Before.ChannelID.Get()
		}
		afterCh, _ := e.After.ChannelID.Get()
		if beforeCh != afterCh {
			logger.Info("Ses durumu degisti", "guild_id", gid, "user_id", e.After.UserID, "from_channel", beforeCh, "to_channel", afterCh)
		}
	})

	c.OnPollVoteAdd(func(e *discord.PollVoteAddEvent) {
		logger.Info("Anket oyu eklendi", "user_id", e.UserID, "message_id", e.MessageID, "answer_id", e.AnswerID)
	})

	c.OnPollVoteRemove(func(e *discord.PollVoteRemoveEvent) {
		logger.Info("Anket oyu kaldirildi", "user_id", e.UserID, "message_id", e.MessageID, "answer_id", e.AnswerID)
	})

	c.OnAutoModActionExecution(func(e *discord.AutoModActionExecutionEvent) {
		kw, _ := e.MatchedKeyword.Get()
		logger.Warn("AutoMod aksiyonu calisti", "guild_id", e.GuildID, "rule_id", e.RuleID, "user_id", e.UserID, "keyword", kw)
		sendLog(
			context.Background(),
			"AutoMod Tetiklendi",
			fmt.Sprintf("Kullanici: %s\nKural ID: `%d`\nEslesen: `%s`", formatters.UserMention(e.UserID), e.RuleID, kw),
			formatters.ColorRed,
		)
	})

	c.OnAuditLogEntryCreate(func(e *discord.AuditLogEntryCreateEvent) {
		gid := e.GuildID.ValueOr(0)
		uid, _ := e.UserID.Get()
		reason := e.Reason.ValueOr("")
		logger.Info("Denetim kaydi olustu", "guild_id", gid, "action_type", e.ActionType, "actor_id", uid, "reason", reason)
		sendLog(
			context.Background(),
			"Yeni Denetim Kaydi (AuditLog)",
			fmt.Sprintf("Islem Kodu: `%d`\nYetkili: %s\nSebep: `%s`", e.ActionType, formatters.UserMention(uid), reason),
			formatters.ColorGold,
		)
	})
}
