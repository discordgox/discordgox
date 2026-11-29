# discord.go Bağımsız Canlı Test Botu (`testbot`)

Bu proje, `github.com/discordgox/discord.go` kütüphanesi ve Go standart kütüphanesi dışında üçüncü parti Go bağımlılığı kullanmadan (yerel `replace` ile) Discord API v10 özelliklerini gerçek zamanlı doğrulayan bağımsız bir bottur.

## 1. Kurulum ve Çalıştırma

1. Örnek çevre dosyasını kopyalayın:
   ```bash
   cd testbot
   cp .env.example .env
   ```
2. `testbot/.env` dosyasını doldurun:
   - `DISCORD_TOKEN`: Discord Developer Portal üzerindeki bot token'ı.
   - `DISCORD_GUILD_ID`: *(Önerilen)* Test sunucusu ID'si. Verildiğinde komutlar `SmartSyncGuild` ile o sunucuya yüklenir; boş bırakılırsa `SmartSyncGlobal` kullanılır.
   - `DISCORD_LOG_CHANNEL_ID`: *(İsteğe bağlı)* Canlı AuditLog, AutoMod, üye giriş/çıkış ve Gateway RESUME kayıtlarının gönderileceği kanal ID'si.
   - `DISCORD_PRIVILEGED_INTENTS`: Developer Portal üzerinde Presence, Server Members ve Message Content intentleri açıksa `true`, değilse `false` (kapalıyken `true` bırakılırsa Gateway `4014 Disallowed intent` döner).
   - `DISCORD_LOG_LEVEL`: `debug`, `info`, `warn` veya `error`.
   - `DISCORD_WEBHOOK_PUBLIC_KEY` ve `DISCORD_WEBHOOK_ADDR`: *(İsteğe bağlı)* İkisi birlikte verildiğinde Ed25519 imzalı HTTP Interactions sunucusu belirtilen adreste (`/interactions`) başlatılır.
3. Çalıştırma kipleri:
   - Normal bot ve webhook sunucusu:
     ```bash
     go run .
     ```
   - Canlı stres ve dayanıklılık paketi (geçici sandbox kanalı/rolü açar, 6 uçtan uca alt testi çalıştırır ve temizler):
     ```bash
     go run . -stress
     ```

## 2. Test Edilen Komutlar ve Özellikler

### Çekirdek, Telemetri ve Güvenlik Komutları

| Komut | Doğrulanan `discord.go` Özellikleri |
| :--- | :--- |
| `/ping` | `CooldownMiddleware(3s)`, `DeferReply`, `EditReplyBuilder`, `c.Ping()`, `c.ApplicationID()`, `Snowflake.CreatedAt()` |
| `/stats` | `metrics.Funcs` sayaçları, `StateCache` boyutları, `Sweeper` raporları, `stats:refresh` butonu ile `UpdateBuilder` |
| `/cache guild\|roles\|channels\|members\|chunk` | `O(1)` ikincil indeksler (`CacheAll`), `Latest()`, `Presence()`, `VoiceState()`, Gateway Op 8 `RequestGuildMembers` |
| `/presence` | `builders.NewPresence()`, `ActivityBuilder` (Playing/Watching/Listening/Competing/Custom), Gateway Op 3 `SetPresence` |
| `/format` | `formatters` paketi (Markdown, `EscapeMarkdown`, `ParseHexColor`, `TimestampStyle`, `Subtext`, `Heading`, mentionlar) |
| `/permissions` | `member.Permissions(ctx)` ve `channel.PermissionsFor(ctx, uid)` (rol hiyerarşisi + kanal permission overwrite + timeout) |
| `/file` | `MessageBuilder.AddFile` (multipart JSON yükleme) ve `AllowedMentionsBuilder.SuppressAll` |
| `/panic` | `RecoverMiddleware` ve `Router.OnError` ile handler panik yakalama |

### İnteraktif Bileşenler, Components v2, Collector ve Context Menüler

| Komut | Doğrulanan `discord.go` Özellikleri |
| :--- | :--- |
| `/components` | 5 buton stili (Link dahil), `StringSelect`, `UserSelect`, `ChannelSelect`, `RoleSelect`, `{action}:{owner}` parametrik route ve sahip kontrolü |
| `/v2` | Components v2 (`UseComponentsV2`, `Container`, `Section`, `TextDisplay`, `Thumbnail`, `Separator`, `File`, `ActionRow`) |
| `/modal` | `ModalBuilder`, `TextInput` (Short ve Paragraph), `ModalValue`, `ReplyBuilder` ve `FollowUpBuilder` |
| `/search` | `AutocompleteOption`, `Options().Focused()`, `Interaction.Autocomplete` canlı arama |
| `/poll` | `PollBuilder`, `ReplyBuilder(..., withResponse=true)`, `FollowUpBuilder` ile `Message.EndPoll` erken bitirme butonu |
| `/collector` | `Channel.AwaitMessage`, `Message.CollectComponents` (`iter.Seq`), `Message.AwaitReaction` (`collectors.Options`) |
| Sağ Tık -> Apps -> `Kullanıcı Bilgisi` | User Context Menu (`NewUserContextCommand`), `TargetID()`, `Resolved` ve canlı cache birleşimi |
| Sağ Tık -> Apps -> `Mesajı İncele` | Message Context Menu (`NewMessageContextCommand`), `TargetID()`, `Resolved.Messages`, `MessageURL` |

### Yönetim, Paginator, Sub-Manager ve Ses (Voice v8)

| Komut | Doğrulanan `discord.go` Özellikleri |
| :--- | :--- |
| `/admin role list\|create` | `GuildRoleManager` (`CacheAll`, `FetchAll`, `CreateBuilder`, `Delete`), `RequirePermissionsMiddleware`, `rest.WithReason`, cleanup butonu |
| `/admin channel create\|thread` | `GuildChannelManager`, `ChannelBuilder`, `Channel.StartThread`, `Channel.SendContent`, cleanup butonu |
| `/admin automod list\|create` | `GuildAutoModManager`, `AutoModRuleBuilder`, `rest.WithReason`, cleanup butonu |
| `/admin event list\|create` | `GuildScheduledEventManager`, `ScheduledEventBuilder`, `rest.WithReason`, cleanup butonu |
| `/admin audit` / `history` | `iter.Seq2` Paginator (`g.AuditLogs().Paginate`, `ch.Messages().Paginate`) |
| `/admin pins` / `invites` / `expressions` | `Pins().Fetch`, `Invites().FetchAll`, `Emojis()`, `Soundboard()` sub-managerları |
| `/voice join\|silence\|status\|leave` | Voice v8 WebSocket + UDP IP Discovery, `aead_aes256_gcm_rtpsize` şifreli `SendSilence(5)` Opus kareleri, Op 4 ayrılma |

### Prefix Komutları *(MessageContent Intent açıkken)*

- `!ping`: `OnMessageCreate`, `Message.ReplyBuilder`, `Message.React("🏓")`
- `!react`: `ch.SendContent`, `msg.React`, `msg.AwaitReaction`
- `!thread [ad]`: `Message.StartThread` ve thread içine mesaj
- `!panic-event`: Event dispatcher seviyesinde `discord.WithPanicHandler` canlı çökme izolasyonu

## 3. HTTP Webhook Testi ve Stres Paketi Notları

- `-stress` kipi yalnızca REST / Gateway / Sub-Manager / Cache / Collector / Voice(4017) canlı testlerini geçici sunucu kaynakları üzerinden çalıştırıp siler.
- `DISCORD_WEBHOOK_PUBLIC_KEY` ve `DISCORD_WEBHOOK_ADDR` tanımlanırsa `client.WebhookHandler` başlatılır ve `/interactions` yolunda Ed25519 imzalı istekleri doğrudan `Router`'a iletir.
