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
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/types"
)

const defaultDiscordAvatarURL = "https://cdn.discordapp.com/embed/avatars/0.png"

type featureDoc struct {
	Key     string
	Name    string
	Summary string
	Details string
}

var featureCatalog = []featureDoc{
	{Key: "rest", Name: "rest (HTTP Client & Rate Limiter)", Summary: "Bucket bazli atomik rate limiter, 429 retry-after limiti, iter.Seq2 paginator", Details: "`rest.Client`, URL path escape korumasi ve 60sn max retry tavanina sahip HTTP katmani."},
	{Key: "gateway", Name: "gateway (Multi-Shard WebSocket)", Summary: "zstd-stream/zlib-stream destekli shard yoneticisi ve SessionStore", Details: "Identify throttling, heartbeat latency takibi ve URL downgrade korumasina sahip Gateway motoru."},
	{Key: "cache", Name: "cache (O(1) Indexed StateCache)", Summary: "Sunucu/kanal ikincil indeksleri, LRU/TTL politikasi ve background Sweeper", Details: "SafeClone opsiyonu, GUILD_CREATE tam hidrasyon ve O(1) scope sorgulari."},
	{Key: "router", Name: "router (Parametrik Etkilesim Yonlendiricisi)", Summary: "Slash, subcommand, autocomplete, buton, select, modal ve Ed25519 webhook", Details: "`{param}` yakalama, RecoverMiddleware, CooldownMiddleware, RequirePermissionsMiddleware ve SmartSync."},
	{Key: "builders", Name: "builders (Fluent API v10 Payloads)", Summary: "Embed, SlashCommand, Components v1/v2, Modal, Poll, Role, Channel, AutoMod", Details: "Gondermeden once yerel Discord limitlerini kontrol eden akici builder seti."},
	{Key: "collectors", Name: "collectors (Await & Stream Events)", Summary: "Go iter.Seq tabanli AwaitMessage, AwaitComponent, AwaitReaction", Details: "Timeout, IdleTimeout, Max ve Filter kurallariyla etkileşim/mesaj toplama."},
	{Key: "voice", Name: "voice (Voice Gateway v8 & AEAD UDP)", Summary: "Opus RTP aead_aes256_gcm_rtpsize sifreleme ve DAVE koordinasyonu", Details: "100% saf Go Voice Gateway v8 transport ve IP discovery katmani."},
	{Key: "permissions", Name: "permissions (Yetki Hesaplayici)", Summary: "Guild rol hiyerarsisi + kanal PermissionOverwrite birlesimi", Details: "`member.Permissions(ctx)` ve `channel.PermissionsFor(ctx, uid)` hesaplamalari."},
	{Key: "bitfield", Name: "bitfield (Intents, Permissions, Flags)", Summary: "64-bit bitmask yardimcilari, Has/Any/Missing/Names", Details: "Gateway intent'leri, mesaj bayraklari ve tum Discord izin bitleri."},
	{Key: "snowflake", Name: "snowflake (Discord ID & Zaman)", Summary: "0-alloc ID ayristirma, CreatedAt(), WorkerID, JSON v1/v2 codec", Details: "64-bit Discord kimliklerinden tarih/saat ve mention cikarma."},
	{Key: "option", Name: "option (Optional & Nullable PATCH)", Summary: "2-durumlu Optional[T] ve 3-durumlu PATCH Nullable[T]", Details: "JSON'da undefined, null ve zero-value (0, false) ayrimini korur."},
	{Key: "formatters", Name: "formatters (Markdown, Escaper, Renk)", Summary: "Bold, Heading, Subtext, CodeBlock, Timestamp ve ParseHexColor", Details: "Discord markdown bicimlendirme ve dinamik `<t:...:R>` zaman damgalari."},
	{Key: "metrics", Name: "metrics (Zero-Dep Observability)", Summary: "Prometheus/OTel dostu zero-dep Telemetry Recorder ve Funcs", Details: "REST, Gateway ve Cache metriklerini dis bagimlilik olmadan toplar."},
	{Key: "types", Name: "types (v10 Modeller & APIError)", Summary: "encoding/json/v2 + v1 uyumlu API v10 modelleri ve ErrCode esleme", Details: "`errors.Is(err, types.ErrCodeMissingPermissions)` ve `FlattenErrors()` destekli hatalar."},
	{Key: "submanagers", Name: "submanagers (Zero-Alloc Value Handles)", Summary: "guild.Roles(), ch.Messages(), m.Reactions() value-type yoneticiler", Details: "Bellek ayirmadan (0 B/op) state cache ve REST sub-kaynak yonetimi."},
}

func registerInteractiveRoutes(r *discord.Router, c *discord.Client, _ *BotTelemetry, _ *slog.Logger) {
	// 1. /components (v1 ActionRows: 5 Button styles + String/User/Channel/Role SelectMenus)
	compCmd := builders.NewSlashCommand("components", "Butonlar ve tum Select Menu turleriyle interaktif v1 testi")
	r.MustCommand(compCmd, func(ictx *discord.InteractionContext) error {
		uid := callerUserID(ictx)
		msg := buildInteractiveDemo(uid, "Bir butona basin veya asagidaki menulerden secim yapin.", formatters.ColorBlurple, false)
		_, err := ictx.ReplyBuilder(ictx.Context(), msg, false, false)
		return err
	})

	r.MustButton("demo:btn:{action}:{owner}", func(ictx *discord.InteractionContext) error {
		if !guardOwner(ictx) {
			return nil
		}
		action := ictx.Params.Value("action")
		owner, _ := ictx.Params.Snowflake("owner")

		color := formatters.ColorBlurple
		status := fmt.Sprintf("Son basilan buton: **%s** (`demo:btn:%s:%d`)", action, action, owner)
		disabled := false

		switch action {
		case "secondary":
			color = formatters.ColorGrey
		case "success":
			color = formatters.ColorGreen
		case "danger":
			color = formatters.ColorRed
			disabled = true
			status = "Danger butonuna basildi! Tum bilesenler `SetDisabled(true)` ile kilitlendi."
		}

		msg := buildInteractiveDemo(owner, status, color, disabled)
		_, err := ictx.UpdateBuilder(ictx.Context(), msg, false)
		return err
	})

	r.MustSelectMenu("demo:select:{kind}:{owner}", func(ictx *discord.InteractionContext) error {
		if !guardOwner(ictx) {
			return nil
		}
		kind := ictx.Params.Value("kind")
		owner, _ := ictx.Params.Snowflake("owner")
		vals := ictx.Values()

		color := formatters.ColorBlurple
		if kind == "color" && len(vals) > 0 {
			switch vals[0] {
			case "green":
				color = formatters.ColorGreen
			case "red":
				color = formatters.ColorRed
			case "gold":
				color = formatters.ColorGold
			}
		}

		status := fmt.Sprintf("Menu turu: `%s`\nSecilen degerler: `%s`", kind, strings.Join(vals, "`, `"))
		msg := buildInteractiveDemo(owner, status, color, false)
		_, err := ictx.UpdateBuilder(ictx.Context(), msg, false)
		return err
	})

	// 2. /v2 (Components v2 Showcase: Container, Section, Thumbnail, Separator, File, Button)
	v2Cmd := builders.NewSlashCommand("v2", "Components v2 (Container, Section, Thumbnail, Separator, File) canli testi")
	r.MustCommand(v2Cmd, func(ictx *discord.InteractionContext) error {
		avatar := botAvatarURL(c)
		msg := buildV2Message(avatar, false, 0)
		_, err := ictx.ReplyBuilder(ictx.Context(), msg, false, false)
		return err
	})

	r.MustButton("v2:toggle:{state}:{count}", func(ictx *discord.InteractionContext) error {
		state := ictx.Params.Value("state")
		count, _ := ictx.Params.Int("count")
		dark := state == "green"
		msg := buildV2Message(botAvatarURL(c), dark, int(count))
		_, err := ictx.UpdateBuilder(ictx.Context(), msg, false)
		return err
	})

	r.MustButton("v2:modal:{topic}", func(ictx *discord.InteractionContext) error {
		topic := ictx.Params.Value("topic")
		return ictx.ShowModal(ictx.Context(), buildFeedbackModal(topic))
	})

	// 3. /modal (ModalBuilder + TextInput + ModalValue + FollowUpBuilder)
	modalCmd := builders.NewSlashCommand("modal", "Popup Modal formu ac ve yaniti canli yakala").
		AddOptions(
			builders.StringOption("topic", "Form konusu (parametre olarak tasinir)").SetRequired(false).SetMaxLength(32),
		)

	r.MustCommand(modalCmd, func(ictx *discord.InteractionContext) error {
		topic, ok := ictx.Options().String("topic")
		if !ok || strings.TrimSpace(topic) == "" {
			topic = "genel"
		}
		return ictx.ShowModal(ictx.Context(), buildFeedbackModal(topic))
	})

	r.MustModal("modal:feedback:{topic}", func(ictx *discord.InteractionContext) error {
		topic := ictx.Params.Value("topic")
		title, _ := ictx.ModalValue("title")
		body, _ := ictx.ModalValue("body")

		emb := builders.NewEmbed().
			SetTitle("Modal Gonderimi Alindi").
			SetColor(formatters.ColorGreen).
			AddField("Konu Parametresi", "`"+topic+"`", true).
			AddField("Baslik (`ModalValue`)", formatters.EscapeMarkdown(title), true).
			AddField("Icerik", formatters.CodeBlock("", body), false).
			SetTimestampNow()

		if _, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), false, false); err != nil {
			return err
		}

		// Also exercise FollowUpBuilder after initial Reply.
		_, err := ictx.FollowUpBuilder(
			ictx.Context(),
			builders.NewMessage().SetContent("Ek bilgi: bu mesaj `FollowUpBuilder(..., ephemeral: true)` ile gonderildi."),
			true,
		)
		return err
	})

	// 4. /search (AutocompleteOption + Options().Focused() + Interaction.Autocomplete)
	searchCmd := builders.NewSlashCommand("search", "Autocomplete destekli discord.go paket katalogu").
		AddOptions(
			builders.StringOption("query", "Aranacak paket veya ozellik adi").SetRequired(true).SetAutocomplete(true),
		)

	r.MustCommand(searchCmd, func(ictx *discord.InteractionContext) error {
		query, _ := ictx.Options().String("query")
		qLower := strings.ToLower(strings.TrimSpace(query))

		var matched *featureDoc
		for i := range featureCatalog {
			item := &featureCatalog[i]
			if item.Key == qLower || strings.Contains(strings.ToLower(item.Name), qLower) {
				matched = item
				break
			}
		}

		if matched == nil {
			emb := builders.NewEmbed().
				SetTitle("Sonuc Bulunamadi").
				SetDescription(fmt.Sprintf("`%s` ile eslesen bir alt sistem bulunamadi. Otomatik tamamlama listesini deneyin.", formatters.EscapeMarkdown(query))).
				SetColor(formatters.ColorOrange)
			_, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), true, false)
			return err
		}

		emb := builders.NewEmbed().
			SetTitle("Alt Sistem: "+matched.Name).
			SetDescription(matched.Details).
			AddField("Ozet", matched.Summary, false).
			SetColor(formatters.ColorBlurple).
			SetTimestampNow()
		_, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), false, false)
		return err
	})

	r.AutocompleteOption("search", "query", func(ictx *discord.InteractionContext) error {
		_, _, typed, _ := ictx.Options().Focused()
		needle := strings.ToLower(strings.TrimSpace(typed))

		choices := make([]types.ApplicationCommandOptionChoice, 0, len(featureCatalog))
		for _, item := range featureCatalog {
			if needle == "" ||
				strings.Contains(item.Key, needle) ||
				strings.Contains(strings.ToLower(item.Name), needle) ||
				strings.Contains(strings.ToLower(item.Summary), needle) {
				choices = append(choices, types.ApplicationCommandOptionChoice{
					Name:  item.Name,
					Value: item.Key,
				})
				if len(choices) >= 25 {
					break
				}
			}
		}
		return ictx.Autocomplete(ictx.Context(), choices...)
	})

	// 5. /poll (PollBuilder + withResponse=true + FollowUp EndPoll button)
	pollCmd := builders.NewSlashCommand("poll", "Yerel Discord Anketi (Poll) olustur ve erken bitir").
		SetContexts(types.InteractionContextGuild).
		AddOptions(
			builders.StringOption("question", "Anket sorusu").SetRequired(true).SetMaxLength(300),
			builders.StringOption("opt1", "1. secenek").SetRequired(true).SetMaxLength(55),
			builders.StringOption("opt2", "2. secenek").SetRequired(true).SetMaxLength(55),
			builders.StringOption("opt3", "3. secenek (opsiyonel)").SetRequired(false).SetMaxLength(55),
			builders.StringOption("opt4", "4. secenek (opsiyonel)").SetRequired(false).SetMaxLength(55),
			builders.IntegerOption("hours", "Anket suresi (saat, varsayilan 1)").SetMinValue(1).SetMaxValue(24).SetRequired(false),
			builders.BooleanOption("multi", "Coklu secime izin verilsin mi?").SetRequired(false),
		)

	r.MustCommand(pollCmd, func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		opts := ictx.Options()
		question, _ := opts.String("question")
		opt1, _ := opts.String("opt1")
		opt2, _ := opts.String("opt2")
		opt3, _ := opts.String("opt3")
		opt4, _ := opts.String("opt4")
		hours, hasHours := opts.Int("hours")
		multi, _ := opts.Bool("multi")

		if !hasHours || hours <= 0 {
			hours = 1
		}

		poll := builders.NewPoll(question).
			SetDurationHours(int(hours)).
			SetMultiSelect(multi).
			AddAnswer(opt1, &types.EmojiData{Name: option.Value("1️⃣")}).
			AddAnswer(opt2, &types.EmojiData{Name: option.Value("2️⃣")})
		if opt3 != "" {
			poll.AddAnswer(opt3, &types.EmojiData{Name: option.Value("3️⃣")})
		}
		if opt4 != "" {
			poll.AddAnswer(opt4, &types.EmojiData{Name: option.Value("4️⃣")})
		}

		// withResponse=true returns the created *discord.Message so we know its MessageID.
		msg, err := ictx.ReplyBuilder(ctx, builders.NewMessage().SetPoll(poll), false, true)
		if err != nil {
			return err
		}
		if msg != nil {
			ctrl := builders.NewMessage().
				SetContent("Anketi istediginiz zaman asagidaki dugmeyle sonlandirabilirsiniz (`Message.EndPoll`).").
				AddActionRow(
					builders.NewActionRow(
						builders.NewDangerButton(fmt.Sprintf("poll:end:%d:%d", msg.ChannelID(), msg.ID()), "Anketi Erken Bitir"),
					),
				)
			_, _ = ictx.FollowUpBuilder(ctx, ctrl, true)
		}
		return nil
	})

	r.MustButton("poll:end:{channelID}:{messageID}", func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		chID, okCh := ictx.Params.Snowflake("channelID")
		msgID, okMsg := ictx.Params.Snowflake("messageID")
		if !okCh || !okMsg {
			return errors.New("gecersiz anket kimlik parametreleri")
		}
		msg, err := c.Messages.Fetch(ctx, chID, msgID)
		if err != nil {
			return err
		}
		if _, err := msg.EndPoll(ctx); err != nil {
			return err
		}
		doneMsg := builders.NewMessage().
			SetContent(fmt.Sprintf("Anket (`%d`) basariyla sonlandirildi.", msgID)).
			AddActionRow(
				builders.NewActionRow(
					builders.NewSecondaryButton("poll:done", "Sonlandirildi").SetDisabled(true),
				),
			)
		_, err = ictx.UpdateBuilder(ctx, doneMsg, false)
		return err
	})

	// 6. /collector (AwaitMessage, CollectComponents iter.Seq, AwaitReaction)
	collectorCmd := builders.NewSlashCommand("collector", "collectors paketiyle canli mesaj, buton ve tepki toplama testi").
		AddOptions(
			builders.StringOption("mode", "Test modu").SetRequired(true).
				AddChoice("Mesaj Bekle (AwaitMessage)", "message").
				AddChoice("Buton Sayaci (CollectComponents)", "buttons").
				AddChoice("Tepki Bekle (AwaitReaction)", "reactions"),
		)

	r.MustCommand(collectorCmd, func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		mode, _ := ictx.Options().String("mode")
		uid := callerUserID(ictx)

		switch mode {
		case "message":
			if _, err := ictx.ReplyContent(ctx, "15 saniye icinde bu kanala **herhangi bir mesaj** yazin (`Channel.AwaitMessage` testi)...", false); err != nil {
				return err
			}
			ch, ok := c.Channels.Cache(ictx.ChannelID())
			if !ok {
				var fetchErr error
				ch, fetchErr = c.Channels.Fetch(ctx, ictx.ChannelID())
				if fetchErr != nil {
					return fetchErr
				}
			}

			waitCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			caught, awaitErr := ch.AwaitMessage(waitCtx, collectors.Options[*discord.MessageCreateEvent]{
				Timeout: 15 * time.Second,
				Filter: func(ev *discord.MessageCreateEvent) bool {
					return ev != nil && ev.Author() != nil && ev.Author().ID() == uid
				},
			})
			if awaitErr != nil {
				if errors.Is(awaitErr, collectors.ErrTimeout) {
					_, _ = ictx.FollowUpBuilder(context.Background(), builders.NewMessage().SetContent("Sure doldu: 15 saniye icinde mesaj gelmedi."), false)
					return nil
				}
				return awaitErr
			}

			emb := builders.NewEmbed().
				SetTitle("AwaitMessage Basarili!").
				SetDescription(fmt.Sprintf("Yakalanan mesaj: %s\nIcerik: %s", caught.URL(), formatters.InlineCode(caught.Content()))).
				SetColor(formatters.ColorGreen).
				SetTimestampNow()
			_, err2 := ictx.FollowUpBuilder(context.Background(), builders.NewMessage().AddEmbeds(emb), false)
			return err2

		case "buttons":
			incID := fmt.Sprintf("col_inc_%d", ictx.ID())
			stopID := fmt.Sprintf("col_stop_%d", ictx.ID())

			msg, err := ictx.ReplyBuilder(ctx, buildCollectorCounterMsg(0, incID, stopID, false, "Baslamak icin +1 dugmesine basin (max 5 tiklama / 20sn)."), false, true)
			if err != nil {
				return err
			}
			if msg == nil {
				return errors.New("collector icin mesaj nesnesi alinamadi")
			}

			waitCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()

			col := msg.CollectComponents(waitCtx, collectors.Options[*discord.Interaction]{
				Timeout: 20 * time.Second,
				Max:     5,
				Filter: func(inter *discord.Interaction) bool {
					if inter == nil || inter.User() == nil || inter.User().ID() != uid {
						return false
					}
					cid := inter.CustomID()
					return cid == incID || cid == stopID
				},
			})

			count := 0
			stoppedByUser := false
			for ci := range col.All() {
				if ci.CustomID() == stopID {
					stoppedByUser = true
					col.Stop()
					_, _ = ci.UpdateBuilder(waitCtx, buildCollectorCounterMsg(count, incID, stopID, true, "Kullanici tarafindan durduruldu."), false)
					break
				}
				count++
				_, _ = ci.UpdateBuilder(waitCtx, buildCollectorCounterMsg(count, incID, stopID, false, fmt.Sprintf("Sayac artirildi! (%d/5)", count)), false)
			}

			if !stoppedByUser {
				reason := string(col.EndReason())
				if reason == "" {
					reason = "tamamlandi"
				}
				_, _ = ictx.EditReplyBuilder(context.Background(), buildCollectorCounterMsg(count, incID, stopID, true, fmt.Sprintf("Collector sonlandi (`%s`).", reason)))
			}
			return nil

		case "reactions":
			msg, err := ictx.ReplyBuilder(ctx, builders.NewMessage().SetContent("15 saniye icinde asagidaki tepkilerden birine tiklayin (`Message.AwaitReaction` testi):"), false, true)
			if err != nil {
				return err
			}
			if msg == nil {
				return errors.New("reaction collector icin mesaj nesnesi alinamadi")
			}
			_ = msg.React(ctx, "👍")
			_ = msg.React(ctx, "👎")

			waitCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			re, awaitErr := msg.AwaitReaction(waitCtx, collectors.Options[*discord.ReactionAddEvent]{
				Timeout: 15 * time.Second,
				Filter: func(ev *discord.ReactionAddEvent) bool {
					return ev != nil && ev.UserID == uid
				},
			})
			if awaitErr != nil {
				if errors.Is(awaitErr, collectors.ErrTimeout) {
					_, _ = ictx.EditReplyBuilder(context.Background(), builders.NewMessage().SetContent("Sure doldu: 15 saniye icinde tepki secilmedi."))
					return nil
				}
				return awaitErr
			}
			emojiName, _ := re.Emoji.Name.Get()
			_, _ = ictx.EditReplyBuilder(context.Background(), builders.NewMessage().SetContent(fmt.Sprintf("Yakalanan tepki: %s (kullanici `%d`)", emojiName, re.UserID)))
			return nil

		default:
			return fmt.Errorf("bilinmeyen collector modu: %q", mode)
		}
	})

	// 7. Context Menu Commands (User & Message)
	userCtxCmd := builders.NewUserContextCommand("Kullanıcı Bilgisi").
		SetContexts(types.InteractionContextGuild)

	r.MustCommand(userCtxCmd, func(ictx *discord.InteractionContext) error {
		ctx := ictx.Context()
		targetID, ok := ictx.TargetID()
		if !ok {
			return errors.New("hedef kullanici bulunamadi")
		}

		var (
			username   = fmt.Sprintf("user-%d", targetID)
			avatarURL  string
			roleCount  int
			presence   = "bilinmiyor"
			voiceChan  = "yok"
			joinedText = "bilinmiyor"
		)

		if ictx.Data.Data != nil && ictx.Data.Data.Resolved != nil {
			if u, exists := ictx.Data.Data.Resolved.Users[targetID]; exists {
				username = u.DisplayName()
				avatarURL = (&discord.User{Client: c, Data: u}).AvatarURL(&discord.CDNOptions{Size: 256})
			}
			if m, exists := ictx.Data.Data.Resolved.Members[targetID]; exists {
				roleCount = len(m.Roles)
				if !m.JoinedAt.IsZero() {
					joinedText = formatters.Timestamp(m.JoinedAt, formatters.TimestampRelative)
				}
			}
		}

		if gid, ok := ictx.GuildID(); ok {
			if g, cached := c.Guilds.Cache(gid); cached {
				if cm, ok := g.Members().Cache(targetID); ok {
					if p, hasP := cm.Presence(); hasP && p.Status != "" {
						presence = string(p.Status)
					}
					if vs, hasVS := cm.VoiceState(); hasVS {
						if cid, hasCh := vs.ChannelID.Get(); hasCh && cid != 0 {
							voiceChan = formatters.ChannelMention(cid)
						}
					}
					if roleCount == 0 {
						roleCount = len(cm.Data.Roles)
					}
				}
			}
		}

		emb := builders.NewEmbed().
			SetTitle("Kullanıcı Bilgisi: "+username).
			SetColor(formatters.ColorBlurple).
			AddField("ID", fmt.Sprintf("`%d`", targetID), true).
			AddField("Hesap Olusturma", formatters.Timestamp(targetID.CreatedAt(), formatters.TimestampRelative), true).
			AddField("Sunucuya Katilim", joinedText, true).
			AddField("Rol Sayisi", fmt.Sprintf("%d", roleCount), true).
			AddField("Durum", "`"+presence+"`", true).
			AddField("Ses Kanali", voiceChan, true).
			SetTimestampNow()
		if avatarURL != "" {
			emb.SetThumbnail(avatarURL)
		}

		_, err := ictx.ReplyBuilder(ctx, builders.NewMessage().AddEmbeds(emb), true, false)
		return err
	})

	msgCtxCmd := builders.NewMessageContextCommand("Mesajı İncele").
		SetContexts(types.InteractionContextGuild)

	r.MustCommand(msgCtxCmd, func(ictx *discord.InteractionContext) error {
		targetID, ok := ictx.TargetID()
		if !ok {
			return errors.New("hedef mesaj bulunamadi")
		}
		if ictx.Data.Data == nil || ictx.Data.Data.Resolved == nil {
			return errors.New("resolved mesaj verisi eksik")
		}
		md, exists := ictx.Data.Data.Resolved.Messages[targetID]
		if !exists {
			return errors.New("resolved mesaj haritasinda mesaj bulunamadi")
		}

		authorName := "Bilinmiyor"
		if md.Author != nil {
			authorName = fmt.Sprintf("%s (`%d`)", formatters.EscapeMarkdown(md.Author.DisplayName()), md.Author.ID)
		}
		preview := md.Content
		if len(preview) > 250 {
			preview = preview[:250] + "..."
		}
		if preview == "" {
			preview = "_(metin icerigi yok)_"
		}
		gid, _ := ictx.GuildID()
		jumpURL := formatters.MessageURL(gid, md.ChannelID, md.ID)

		emb := builders.NewEmbed().
			SetTitle("Mesaj Inceleme Raporu").
			SetColor(formatters.ColorAqua).
			AddField("Yazar", authorName, true).
			AddField("Mesaj Zamani", formatters.Timestamp(md.ID.CreatedAt(), formatters.TimestampRelative), true).
			AddField("Git", formatters.Hyperlink("Mesaja Atla", jumpURL), true).
			AddField("Bilesenler", fmt.Sprintf("Embed: **%d** | Component: **%d** | Ek: **%d**", len(md.Embeds), len(md.Components), len(md.Attachments)), false).
			AddField("Icerik Onizleme", preview, false).
			SetTimestampNow()

		_, err := ictx.ReplyBuilder(ictx.Context(), builders.NewMessage().AddEmbeds(emb), true, false)
		return err
	})
}

func buildInteractiveDemo(owner discord.Snowflake, status string, color int, disabled bool) *builders.MessageBuilder {
	emb := builders.NewEmbed().
		SetTitle("Interaktif Bilesenler Test Paneli (v1)").
		SetDescription(status).
		SetColor(color).
		AddField("Yetkili Kullanici", formatters.UserMention(owner), true).
		AddField("Desenler", "`demo:btn:{action}:{owner}`\n`demo:select:{kind}:{owner}`", true).
		SetTimestampNow()

	rowButtons := builders.NewActionRow(
		builders.NewPrimaryButton(fmt.Sprintf("demo:btn:primary:%d", owner), "Primary").SetDisabled(disabled),
		builders.NewSecondaryButton(fmt.Sprintf("demo:btn:secondary:%d", owner), "Secondary").SetDisabled(disabled),
		builders.NewSuccessButton(fmt.Sprintf("demo:btn:success:%d", owner), "Success").SetDisabled(disabled),
		builders.NewDangerButton(fmt.Sprintf("demo:btn:danger:%d", owner), "Kilitle (Danger)").SetDisabled(disabled),
		builders.NewLinkButton("https://discord.com/developers/docs/intro", "Docs"),
	)

	rowString := builders.NewActionRow(
		builders.NewStringSelectMenu(fmt.Sprintf("demo:select:color:%d", owner)).
			SetPlaceholder("Bir tema rengi secin (StringSelect)").
			SetDisabled(disabled).
			AddOption("Blurple", "blurple", "Standart Discord mor/mavi", false).
			AddOption("Yesil", "green", "Basari yesili", false).
			AddOption("Kirmizi", "red", "Uyari kirmizisi", false).
			AddOption("Altin", "gold", "Altin sarisi", false),
	)

	rowUser := builders.NewActionRow(
		builders.NewUserSelectMenu(fmt.Sprintf("demo:select:user:%d", owner)).
			SetPlaceholder("Bir kullanici secin (UserSelect)").
			SetDisabled(disabled),
	)

	rowChan := builders.NewActionRow(
		builders.NewChannelSelectMenu(fmt.Sprintf("demo:select:channel:%d", owner)).
			SetPlaceholder("Bir metin/ses kanali secin (ChannelSelect)").
			AddChannelTypes(types.ChannelTypeGuildText, types.ChannelTypeGuildVoice).
			SetDisabled(disabled),
	)

	rowRole := builders.NewActionRow(
		builders.NewRoleSelectMenu(fmt.Sprintf("demo:select:role:%d", owner)).
			SetPlaceholder("Bir rol secin (RoleSelect)").
			SetDisabled(disabled),
	)

	return builders.NewMessage().
		AddEmbeds(emb).
		AddActionRow(rowButtons, rowString, rowUser, rowChan, rowRole).
		SetAllowedMentions(builders.NewAllowedMentions().SuppressAll())
}

func buildV2Message(avatarURL string, green bool, clickCount int) *builders.MessageBuilder {
	if avatarURL == "" {
		avatarURL = defaultDiscordAvatarURL
	}
	accent := formatters.ColorBlurple
	stateText := "Blurple Tema"
	nextState := "green"
	if green {
		accent = formatters.ColorGreen
		stateText = "Yesil Tema"
		nextState = "blurple"
	}

	sampleContent := fmt.Sprintf("discord.go Components v2 FileComponent Canli Test Dosyasi\nTema: %s\nTiklama Sayisi: %d\nTarih: %s\n",
		stateText, clickCount, time.Now().Format(time.RFC3339),
	)

	container := builders.NewContainer().
		SetAccentColor(accent).
		AddSection(
			builders.NewSection().
				AddText(formatters.Heading("discord.go Components v2 Canli Karti", 2)).
				AddText("Container, Section, TextDisplay, Thumbnail, Separator, File ve ActionRow bilesenleri tek mesajda!").
				SetThumbnailAccessory(builders.NewThumbnail(avatarURL).SetDescription("Bot avatar thumbnail")),
		).
		AddSeparator(builders.SeparatorLarge()).
		AddSection(
			builders.NewSection().
				AddText(fmt.Sprintf("Aktif Durum: **%s** • Toplam Tiklama: **%d**", stateText, clickCount)).
				SetButtonAccessory(builders.NewPrimaryButton(fmt.Sprintf("v2:toggle:%s:%d", nextState, clickCount+1), "Tema Degistir")),
		).
		AddSeparator(builders.SeparatorSmall()).
		AddFile(builders.NewFileComponent("v2-sample.txt")).
		AddActionRow(
			builders.NewActionRow(
				builders.NewSuccessButton("v2:modal:v2_card", "Modal Formu Ac"),
				builders.NewLinkButton("https://go.dev", "Go 1.27"),
			),
		)

	return builders.NewMessage().
		UseComponentsV2().
		AddComponents(container).
		AddFile("v2-sample.txt", []byte(sampleContent))
}

func buildFeedbackModal(topic string) *builders.ModalBuilder {
	clean := strings.TrimSpace(topic)
	clean = strings.NewReplacer(":", "-", "/", "-").Replace(clean)
	if clean == "" {
		clean = "genel"
	}
	return builders.NewModal("modal:feedback:"+clean, "discord.go Geri Bildirim Formu").
		AddActionRow(
			builders.NewActionRow(
				builders.NewTextInput("title", types.TextInputStyleShort).
					SetLabel("Baslik").
					SetPlaceholder("Orn: Router ergonomisi cok temiz").
					SetRequired(true).
					SetMinLength(3).
					SetMaxLength(80),
			),
		).
		AddActionRow(
			builders.NewActionRow(
				builders.NewTextInput("body", types.TextInputStyleParagraph).
					SetLabel("Detayli Notlar").
					SetPlaceholder("Canli test sirasindaki gozlemlerinizi yazin...").
					SetRequired(true).
					SetMinLength(5).
					SetMaxLength(1000),
			),
		)
}

func buildCollectorCounterMsg(count int, incID, stopID string, disabled bool, status string) *builders.MessageBuilder {
	emb := builders.NewEmbed().
		SetTitle("Collector Canli Sayac Testi").
		SetDescription(status).
		SetColor(formatters.ColorBlurple).
		AddField("Mevcut Sayac", fmt.Sprintf("**%d**", count), true).
		SetTimestampNow()

	return builders.NewMessage().
		AddEmbeds(emb).
		AddActionRow(
			builders.NewActionRow(
				builders.NewSuccessButton(incID, "+1 Artir").SetDisabled(disabled),
				builders.NewDangerButton(stopID, "Bitir").SetDisabled(disabled),
			),
		)
}

func callerUserID(ictx *discord.InteractionContext) discord.Snowflake {
	if u := ictx.User(); u != nil {
		return u.ID()
	}
	return 0
}

func guardOwner(ictx *discord.InteractionContext) bool {
	owner, ok := ictx.Params.Snowflake("owner")
	uid := callerUserID(ictx)
	if ok && owner != 0 && uid != owner {
		_, _ = ictx.ReplyContent(ictx.Context(), "Bu kontrol paneli yalnizca komutu calistiran kisiye aittir.", true)
		return false
	}
	return true
}

func botAvatarURL(c *discord.Client) string {
	if c == nil {
		return defaultDiscordAvatarURL
	}
	if u, ok := c.SelfUser(); ok && u != nil {
		if url := u.AvatarURL(&discord.CDNOptions{Size: 256}); url != "" {
			return url
		}
	}
	return defaultDiscordAvatarURL
}
