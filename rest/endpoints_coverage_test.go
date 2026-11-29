package rest

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/discordgox/discord.go/bitfield"
	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/snowflake"
	"github.com/discordgox/discord.go/types"
)

func TestCDNAllHelpers(t *testing.T) {
	t.Parallel()

	cdn := DefaultCDN()
	if got := (&CDN{}).base(); got != DefaultCDNBaseURL {
		t.Fatalf("empty CDN base = %q", got)
	}
	cdnCustom := &CDN{BaseURL: "https://cdn.example.com/"}
	if got := cdnCustom.DefaultAvatarURL(snowflake.ID(10)); !strings.HasPrefix(got, "https://cdn.example.com/embed/avatars/") {
		t.Fatalf("DefaultAvatarURL = %q", got)
	}
	if got := cdn.AvatarURL(10, "", nil); !strings.Contains(got, "/embed/avatars/") {
		t.Fatalf("empty AvatarURL hash = %q", got)
	}
	if got := cdn.AvatarURL(10, "a_hash", &CDNOptions{Size: 256}); !strings.Contains(got, "a_hash.gif?size=256") {
		t.Fatalf("animated AvatarURL = %q", got)
	}
	if got := cdn.AvatarURL(10, "a_hash", &CDNOptions{Format: FormatPNG, ForceStatic: true, Size: 512}); !strings.Contains(got, "a_hash.png?size=512") {
		t.Fatalf("static forced AvatarURL = %q", got)
	}
	if got := cdn.UserBannerURL(10, "", nil); got != "" {
		t.Fatalf("expected empty UserBannerURL, got %q", got)
	}
	if got := cdn.UserBannerURL(10, "ban", nil); !strings.Contains(got, "/banners/10/ban.webp") {
		t.Fatalf("UserBannerURL = %q", got)
	}
	if got := cdn.MemberAvatarURL(1, 2, "", nil); got != "" {
		t.Fatalf("expected empty MemberAvatarURL, got %q", got)
	}
	if got := cdn.MemberAvatarURL(1, 2, "av", nil); !strings.Contains(got, "/guilds/1/users/2/avatars/av.webp") {
		t.Fatalf("MemberAvatarURL = %q", got)
	}
	if got := cdn.GuildIconURL(1, "", nil); got != "" || !strings.Contains(cdn.GuildIconURL(1, "ic", nil), "/icons/1/ic.webp") {
		t.Fatalf("unexpected GuildIconURL")
	}
	if got := cdn.GuildBannerURL(1, "", nil); got != "" || !strings.Contains(cdn.GuildBannerURL(1, "gb", nil), "/banners/1/gb.webp") {
		t.Fatalf("unexpected GuildBannerURL")
	}
	if got := cdn.GuildSplashURL(1, "", nil); got != "" || !strings.Contains(cdn.GuildSplashURL(1, "gs", nil), "/splashes/1/gs.webp") {
		t.Fatalf("unexpected GuildSplashURL")
	}
	if got := cdn.EmojiURL(55, true, nil); !strings.Contains(got, "/emojis/55.gif") {
		t.Fatalf("EmojiURL animated = %q", got)
	}
	if got := cdn.EmojiURL(55, false, &CDNOptions{Format: FormatPNG}); !strings.Contains(got, "/emojis/55.png") {
		t.Fatalf("EmojiURL static = %q", got)
	}
	if got := cdn.RoleIconURL(66, "", nil); got != "" || !strings.Contains(cdn.RoleIconURL(66, "ri", nil), "/role-icons/66/ri.webp") {
		t.Fatalf("unexpected RoleIconURL")
	}
	if got := cdn.StickerURL(77, ""); !strings.Contains(got, "/stickers/77.png") {
		t.Fatalf("StickerURL = %q", got)
	}
}

func TestClientAndRequestOptions(t *testing.T) {
	t.Parallel()

	var (
		seenPath   string
		seenQuery  string
		seenAuth   string
		seenUA     string
		seenReason string
		seenCustom string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		seenUA = r.Header.Get("User-Agent")
		seenReason = r.Header.Get("X-Audit-Log-Reason")
		seenCustom = r.Header.Get("X-Test-Header")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1","username":"u"}`))
	}))
	defer srv.Close()

	customCDN := &CDN{BaseURL: "https://cdn.local"}
	c := New("secret",
		WithBaseURL(srv.URL),
		WithHTTPClient(&http.Client{Timeout: 5 * time.Second}),
		WithAPIVersion(9),
		WithAuthPrefix("Bearer"),
		WithUserAgent("CustomUA/1.0"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithGlobalRequestsPerSecond(100),
		WithRejectOnRateLimit(false),
		WithCDN(customCDN),
		WithMaxRetryAfter(10*time.Second),
	)
	if c.CDN != customCDN || c.Limiter() == nil {
		t.Fatal("WithCDN or Limiter() failed")
	}

	ctx := context.Background()
	_, err := c.GetCurrentUser(ctx,
		WithHeader("X-Test-Header", "abc"),
		WithQuery("extra", "1"),
		WithReason("audit check"),
		WithCustomAuth("Bearer", "CustomTok"),
	)
	if err != nil {
		t.Fatalf("GetCurrentUser error: %v", err)
	}
	if seenPath != "/v9/users/@me" || !strings.Contains(seenQuery, "extra=1") ||
		seenAuth != "Bearer CustomTok" || seenUA != "CustomUA/1.0" ||
		seenReason != url.PathEscape("audit check") ||
		seenCustom != "abc" {
		t.Fatalf("unexpected request metadata: path=%q q=%q auth=%q ua=%q reason=%q custom=%q",
			seenPath, seenQuery, seenAuth, seenUA, seenReason, seenCustom)
	}

	_, err = c.GetGateway(ctx, WithUnauthenticated())
	// Reset auth check via unauthenticated call.
	if err != nil {
		t.Fatalf("GetGateway unauthenticated error: %v", err)
	}
	if seenAuth != "" {
		t.Fatalf("WithUnauthenticated should omit Authorization, got %q", seenAuth)
	}

	// Transient EOF retry verification.
	var eofAttempts atomic.Int32
	eofClient := New("tok",
		WithBaseURL("http://discord.invalid"),
		WithHTTPClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if eofAttempts.Add(1) == 1 {
					return nil, io.EOF
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"url":"wss://retry-ok"}`)),
					Request:    r,
				}, nil
			}),
		}),
	)
	gwURL, err := eofClient.GetGateway(ctx)
	if err != nil || gwURL != "wss://retry-ok" || eofAttempts.Load() != 2 {
		t.Fatalf("transient retry failed: url=%q err=%v attempts=%d", gwURL, err, eofAttempts.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEndpointsDomainMatrix(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		recorded []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		recorded = append(recorded, r.Method+" "+r.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/gateway"):
			_, _ = w.Write([]byte(`{"url":"wss://gw.test"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/gateway/bot"):
			_, _ = w.Write([]byte(`{"url":"wss://gw.test","shards":1}`))
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/sticker-packs"):
			_, _ = w.Write([]byte(`{"sticker_packs":[{"id":"1","name":"Pack"}]}`))
		case r.Method == http.MethodGet && strings.Contains(p, "/applications/") && strings.HasSuffix(p, "/emojis"):
			_, _ = w.Write([]byte(`{"items":[{"id":"1","name":"app_e"}]}`))
		case r.Method == http.MethodGet && strings.Contains(p, "/guilds/") && strings.HasSuffix(p, "/soundboard-sounds"):
			_, _ = w.Write([]byte(`{"items":[{"sound_id":"1","name":"s"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/roles/member-counts"):
			_, _ = w.Write([]byte(`{"10":5}`))
		case r.Method == http.MethodGet && strings.Contains(p, "/answers/"):
			_, _ = w.Write([]byte(`{"users":[{"id":"1","username":"v"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/audit-logs"):
			_, _ = w.Write([]byte(`{"audit_log_entries":[{"id":"1"}]}`))
		case r.Method == http.MethodGet && (strings.HasSuffix(p, "/threads/active") || strings.Contains(p, "/threads/archived/")):
			_, _ = w.Write([]byte(`{"threads":[{"id":"1"}]}`))
		case strings.Contains(p, "/interactions/") && strings.HasSuffix(p, "/callback"):
			if r.URL.Query().Get("with_response") == "true" {
				_, _ = w.Write([]byte(`{"resource":{"message":{"id":"50"}}}`))
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case r.Method == http.MethodGet && isSliceEndpoint(p):
			_, _ = w.Write([]byte(`[{"id":"1","channel_id":"2","sound_id":"3","user":{"id":"4","username":"u"}}]`))
		case r.Method == http.MethodPut && strings.HasSuffix(p, "/commands"):
			_, _ = w.Write([]byte(`[{"id":"1","name":"ping"}]`))
		case (r.Method == http.MethodPatch || r.Method == http.MethodPut) && strings.HasSuffix(p, "/channels") && strings.Contains(p, "/guilds/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && strings.HasSuffix(p, "/roles"):
			_, _ = w.Write([]byte(`[{"id":"1","name":"r"}]`))
		case r.Method == http.MethodPut && strings.Contains(p, "/role-connections/metadata"):
			_, _ = w.Write([]byte(`[{"key":"k","name":"n","description":"d","type":1}]`))
		default:
			_, _ = w.Write([]byte(`{"id":"1","channel_id":"2","guild_id":"3","name":"ok","token":"tok"}`))
		}
	}))
	defer srv.Close()

	c := New("bot-token", WithBaseURL(srv.URL))
	ctx := context.Background()
	const (
		guildID   = snowflake.ID(100)
		channelID = snowflake.ID(200)
		msgID     = snowflake.ID(300)
		userID    = snowflake.ID(400)
		roleID    = snowflake.ID(500)
		appID     = snowflake.ID(600)
		otherID   = snowflake.ID(700)
	)
	now := time.Now().UTC()

	// Core endpoints.go
	if u, err := c.GetGateway(ctx); err != nil || u == "" {
		t.Fatalf("GetGateway = (%q, %v)", u, err)
	}
	if _, err := c.GetGatewayBot(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetUser(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateDM(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuild(ctx, guildID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildChannels(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetChannel(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyChannel(ctx, channelID, ModifyChannelParams{Name: option.Some("gen")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteChannel(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if err := c.TriggerTyping(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateMessage(ctx, channelID, CreateMessageParams{
		Content: option.Some("hi"),
		Files:   []File{{Name: "a.txt", Reader: bytes.NewReader([]byte("x"))}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetMessage(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetMessages(ctx, channelID, GetMessagesParams{Limit: 10, Around: msgID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditMessage(ctx, channelID, msgID, EditMessageParams{Content: option.Value("edited")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMessage(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	recentID := snowflake.FromTime(time.Now().Add(-time.Hour))
	if err := c.BulkDeleteMessages(ctx, channelID, []snowflake.ID{recentID, recentID + 1}); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateReaction(ctx, channelID, msgID, "🔥"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteOwnReaction(ctx, channelID, msgID, "🔥"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EndPoll(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGlobalCommand(ctx, appID, types.ApplicationCommandData{Name: "ping"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BulkOverwriteGlobalCommands(ctx, appID, []types.ApplicationCommandData{{Name: "ping"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BulkOverwriteGuildCommands(ctx, appID, guildID, []types.ApplicationCommandData{{Name: "ping"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateInteractionResponse(ctx, otherID, "tok", types.InteractionCallbackResponse{Type: types.InteractionCallbackChannelMessageWithSource}, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetOriginalInteractionResponse(ctx, appID, "tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditOriginalInteractionResponse(ctx, appID, "tok", EditMessageParams{Content: option.Value("upd")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteOriginalInteractionResponse(ctx, appID, "tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateFollowupMessage(ctx, appID, "tok", CreateMessageParams{Content: option.Some("fup")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditFollowupMessage(ctx, appID, "tok", msgID, EditMessageParams{Content: option.Value("fup2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteFollowupMessage(ctx, appID, "tok", msgID); err != nil {
		t.Fatal(err)
	}

	// Channels & Threads
	if err := c.EditChannelPermissions(ctx, channelID, roleID, EditChannelPermissionsParams{Allow: option.Value(bitfield.PermissionSendMessages)}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteChannelPermission(ctx, channelID, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.FollowAnnouncementChannel(ctx, channelID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetPinnedMessages(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if err := c.PinMessage(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if err := c.UnpinMessage(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CrosspostMessage(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartThreadFromMessage(ctx, channelID, msgID, StartThreadParams{Name: "t1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartThreadWithoutMessage(ctx, channelID, StartThreadParams{Name: "t2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartThreadInForumOrMedia(ctx, channelID, StartForumThreadParams{Name: "t3", Message: CreateMessageParams{Content: option.Some("post")}}); err != nil {
		t.Fatal(err)
	}
	if err := c.JoinThread(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if err := c.AddThreadMember(ctx, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if err := c.LeaveThread(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveThreadMember(ctx, channelID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetThreadMember(ctx, channelID, userID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListThreadMembers(ctx, channelID, ListThreadMembersParams{WithMember: true, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListActiveGuildThreads(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListPublicArchivedThreads(ctx, channelID, ListArchivedThreadsParams{Before: now, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListPrivateArchivedThreads(ctx, channelID, ListArchivedThreadsParams{Before: now, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListJoinedPrivateArchivedThreads(ctx, channelID, otherID, 5); err != nil {
		t.Fatal(err)
	}

	// Guilds
	if _, err := c.ModifyCurrentUser(ctx, ModifyCurrentUserParams{Username: option.Some("bot")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetCurrentUserGuilds(ctx, GetCurrentUserGuildsParams{Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetCurrentUserGuildMember(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if err := c.LeaveGuild(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuild(ctx, guildID, ModifyGuildParams{Name: option.Some("NewG")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuild(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildPreview(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildChannel(ctx, guildID, CreateGuildChannelParams{Name: "ch"}); err != nil {
		t.Fatal(err)
	}
	if err := c.ModifyGuildChannelPositions(ctx, guildID, []types.ChannelPositionEntry{{ID: channelID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildVanityURL(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildWidgetSettings(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildWidget(ctx, guildID, ModifyGuildWidgetParams{Enabled: option.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildWidget(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildWelcomeScreen(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildWelcomeScreen(ctx, guildID, ModifyGuildWelcomeScreenParams{Enabled: option.Value(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildOnboarding(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildOnboarding(ctx, guildID, ModifyGuildOnboardingParams{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildVoiceRegions(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListVoiceRegions(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildIntegrations(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildIntegration(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildPruneCount(ctx, guildID, GuildPruneCountParams{Days: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BeginGuildPrune(ctx, guildID, BeginGuildPruneParams{Days: 7}); err != nil {
		t.Fatal(err)
	}
	if err := c.ModifyCurrentUserVoiceState(ctx, guildID, ModifyCurrentUserVoiceStateParams{ChannelID: option.Some(channelID)}); err != nil {
		t.Fatal(err)
	}
	if err := c.ModifyUserVoiceState(ctx, guildID, userID, ModifyUserVoiceStateParams{ChannelID: channelID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildTemplate(ctx, "tplcode"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildFromTemplate(ctx, "tplcode", CreateGuildFromTemplateParams{Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildTemplates(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildTemplate(ctx, guildID, GuildTemplateParams{Name: option.Some("Tpl")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SyncGuildTemplate(ctx, guildID, "tplcode"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildTemplate(ctx, guildID, "tplcode", GuildTemplateParams{Name: option.Some("Tpl2")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteGuildTemplate(ctx, guildID, "tplcode"); err != nil {
		t.Fatal(err)
	}

	// Members & Bans & Roles & Reactions/Polls & Webhooks/Invites
	if _, err := c.GetGuildMember(ctx, guildID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListGuildMembers(ctx, guildID, ListGuildMembersParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchGuildMembers(ctx, guildID, SearchGuildMembersParams{Query: "al", Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddGuildMember(ctx, guildID, userID, AddGuildMemberParams{AccessToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildMember(ctx, guildID, userID, ModifyGuildMemberParams{Nick: option.Value("n")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyCurrentMember(ctx, guildID, ModifyCurrentMemberParams{Nick: option.Value("me")}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveGuildMember(ctx, guildID, userID); err != nil {
		t.Fatal(err)
	}
	if err := c.AddGuildMemberRole(ctx, guildID, userID, roleID); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveGuildMemberRole(ctx, guildID, userID, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildBans(ctx, guildID, GetGuildBansParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildBan(ctx, guildID, userID); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateGuildBan(ctx, guildID, userID, CreateGuildBanParams{DeleteMessageSeconds: option.Some(60)}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveGuildBan(ctx, guildID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BulkGuildBan(ctx, guildID, BulkGuildBanParams{UserIDs: []snowflake.ID{userID}}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.GetGuildRoles(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildRole(ctx, guildID, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildRole(ctx, guildID, RoleParams{Name: option.Value("Mod")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildRolePositions(ctx, guildID, []types.RolePositionEntry{{ID: roleID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildRole(ctx, guildID, roleID, RoleParams{Name: option.Value("Admin")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildRole(ctx, guildID, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildRoleMemberCounts(ctx, guildID); err != nil {
		t.Fatal(err)
	}

	if _, err := c.GetReactions(ctx, channelID, msgID, "👍", GetReactionsParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteUserReaction(ctx, channelID, msgID, "👍", userID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAllReactions(ctx, channelID, msgID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAllReactionsForEmoji(ctx, channelID, msgID, "👍"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetPollAnswerVoters(ctx, channelID, msgID, 1, GetPollAnswerVotersParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.CreateWebhook(ctx, channelID, CreateWebhookParams{Name: "wh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetChannelWebhooks(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildWebhooks(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetWebhook(ctx, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetWebhookWithToken(ctx, otherID, "wh_tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyWebhook(ctx, otherID, ModifyWebhookParams{Name: option.Some("wh2")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyWebhookWithToken(ctx, otherID, "wh_tok", ModifyWebhookParams{Name: option.Some("wh3")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhook(ctx, otherID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhookWithToken(ctx, otherID, "wh_tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ExecuteWebhook(ctx, otherID, "wh_tok", ExecuteWebhookParams{Content: option.Some("hi"), Wait: true, ThreadID: channelID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetWebhookMessage(ctx, otherID, "wh_tok", msgID, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditWebhookMessage(ctx, otherID, "wh_tok", msgID, channelID, EditMessageParams{Content: option.Value("ed")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhookMessage(ctx, otherID, "wh_tok", msgID, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetInvite(ctx, "inv1", GetInviteParams{WithCounts: true, WithExpiration: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteInvite(ctx, "inv1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetChannelInvites(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateChannelInvite(ctx, channelID, CreateChannelInviteParams{MaxAge: option.Some(60)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildInvites(ctx, guildID); err != nil {
		t.Fatal(err)
	}

	// Moderation / Scheduled Events / Stage / Emojis / Stickers / Soundboard / Commands / Monetization
	if _, err := c.GetGuildAuditLog(ctx, guildID, GetGuildAuditLogParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListAutoModRules(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetAutoModRule(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateAutoModRule(ctx, guildID, CreateAutoModRuleParams{Name: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyAutoModRule(ctx, guildID, otherID, ModifyAutoModRuleParams{Name: option.Some("r2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAutoModRule(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListScheduledEvents(ctx, guildID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateScheduledEvent(ctx, guildID, CreateScheduledEventParams{Name: "ev", ScheduledStartTime: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetScheduledEvent(ctx, guildID, otherID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyScheduledEvent(ctx, guildID, otherID, ModifyScheduledEventParams{Name: option.Some("ev2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteScheduledEvent(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetScheduledEventUsers(ctx, guildID, otherID, GetScheduledEventUsersParams{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateStageInstance(ctx, CreateStageInstanceParams{ChannelID: channelID, Topic: "hi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetStageInstance(ctx, channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyStageInstance(ctx, channelID, ModifyStageInstanceParams{Topic: option.Some("hi2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteStageInstance(ctx, channelID); err != nil {
		t.Fatal(err)
	}

	if _, err := c.ListGuildEmojis(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildEmoji(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildEmoji(ctx, guildID, CreateGuildEmojiParams{Name: "e", Image: "data:image/png;base64,AA=="}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildEmoji(ctx, guildID, otherID, ModifyGuildEmojiParams{Name: option.Some("e2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildEmoji(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListApplicationEmojis(ctx, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetApplicationEmoji(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateApplicationEmoji(ctx, appID, ApplicationEmojiParams{Name: option.Some("ae"), Image: option.Some("data:image/png;base64,AA==")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyApplicationEmoji(ctx, appID, otherID, "ae2"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteApplicationEmoji(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetSticker(ctx, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListStickerPacks(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListGuildStickers(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildSticker(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildSticker(ctx, guildID, CreateGuildStickerParams{Name: "st", Tags: "tag", File: File{Name: "st.png", Reader: bytes.NewReader([]byte("png"))}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildSticker(ctx, guildID, otherID, ModifyGuildStickerParams{Name: option.Some("st2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildSticker(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if err := c.SendSoundboardSound(ctx, channelID, SendSoundboardSoundParams{SoundID: otherID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListDefaultSoundboardSounds(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListGuildSoundboardSounds(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildSoundboardSound(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildSoundboardSound(ctx, guildID, CreateSoundboardSoundParams{Name: "pop", Sound: "data:audio/ogg;base64,AA=="}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ModifyGuildSoundboardSound(ctx, guildID, otherID, ModifySoundboardSoundParams{Name: option.Some("pop2")}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildSoundboardSound(ctx, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGlobalCommand(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditGlobalCommand(ctx, appID, otherID, types.ApplicationCommandData{Name: "p2"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGlobalCommand(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateGuildCommand(ctx, appID, guildID, types.ApplicationCommandData{Name: "gp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildCommand(ctx, appID, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditGuildCommand(ctx, appID, guildID, otherID, types.ApplicationCommandData{Name: "gp2"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGuildCommand(ctx, appID, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListGuildCommandPermissions(ctx, appID, guildID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetGuildCommandPermissions(ctx, appID, guildID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditGuildCommandPermissions(ctx, appID, guildID, otherID, []types.ApplicationCommandPermissionData{{ID: roleID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetCurrentApplication(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EditCurrentApplication(ctx, EditCurrentApplicationParams{Description: option.Some("app")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetApplicationRoleConnectionMetadata(ctx, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateApplicationRoleConnectionMetadata(ctx, appID, []types.ApplicationRoleConnectionMetadataData{{Key: "k", Name: "n", Description: "d"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListSKUs(ctx, appID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListEntitlements(ctx, appID, ListEntitlementsParams{UserID: userID, SKUIDs: []snowflake.ID{otherID}, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetEntitlement(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if err := c.ConsumeEntitlement(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateTestEntitlement(ctx, appID, CreateTestEntitlementParams{SKUID: otherID, OwnerID: guildID, OwnerType: EntitlementOwnerGuild}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteTestEntitlement(ctx, appID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListSKUSubscriptions(ctx, otherID, ListSKUSubscriptionsParams{UserID: userID, Limit: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetSKUSubscription(ctx, otherID, msgID); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	totalCalls := len(recorded)
	mu.Unlock()
	if totalCalls < 110 {
		t.Fatalf("expected >=110 endpoint calls recorded, got %d", totalCalls)
	}
}

func TestPaginatorsMultiPageAndEarlyBreak(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		q := r.URL.Query()
		page2 := q.Get("after") == "2" || q.Get("before") == "1"

		switch {
		case strings.HasSuffix(p, "/messages"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":"2","content":"b"},{"id":"1","content":"a"}]`))
		case strings.HasSuffix(p, "/members") || strings.HasSuffix(p, "/bans"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"user":{"id":"1","username":"u1"}},{"user":{"id":"2","username":"u2"}}]`))
		case strings.Contains(p, "/reactions/"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":"1","username":"u1"},{"id":"2","username":"u2"}]`))
		case strings.Contains(p, "/answers/"):
			if page2 {
				_, _ = w.Write([]byte(`{"users":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"users":[{"id":"1"},{"id":"2"}]}`))
		case strings.HasSuffix(p, "/audit-logs"):
			if page2 {
				_, _ = w.Write([]byte(`{"audit_log_entries":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"audit_log_entries":[{"id":"2"},{"id":"1"}]}`))
		case strings.HasSuffix(p, "/users"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"user":{"id":"1"}},{"user":{"id":"2"}}]`))
		case strings.HasSuffix(p, "/entitlements"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":"1"},{"id":"2"}]`))
		case strings.HasSuffix(p, "/users/@me/guilds"):
			if page2 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":"1"},{"id":"2"}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	c := New("tok", WithBaseURL(srv.URL))
	ctx := context.Background()

	var msgs int
	for _, err := range c.PaginateMessages(ctx, 10, GetMessagesParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		msgs++
	}
	if msgs != 2 {
		t.Fatalf("PaginateMessages count = %d, want 2", msgs)
	}
	// Early break + After mode
	for _, err := range c.PaginateMessages(ctx, 10, GetMessagesParams{After: 1, Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	for _, err := range c.PaginateGuildMembers(ctx, 10, ListGuildMembersParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateGuildBans(ctx, 10, GetGuildBansParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateReactions(ctx, 10, 20, "👍", GetReactionsParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginatePollAnswerVoters(ctx, 10, 20, 1, GetPollAnswerVotersParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateAuditLog(ctx, 10, GetGuildAuditLogParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateScheduledEventUsers(ctx, 10, 20, GetScheduledEventUsersParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateEntitlements(ctx, 10, ListEntitlementsParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range c.PaginateCurrentUserGuilds(ctx, GetCurrentUserGuildsParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func isSliceEndpoint(p string) bool {
	suffixes := []string{
		"/channels", "/messages", "/pins", "/thread-members", "/users/@me/guilds",
		"/regions", "/integrations", "/templates", "/members", "/members/search",
		"/bans", "/roles", "/webhooks", "/invites", "/auto-moderation/rules",
		"/scheduled-events", "/users", "/emojis", "/stickers", "/soundboard-default-sounds",
		"/commands", "/commands/permissions", "/role-connections/metadata", "/skus", "/entitlements", "/subscriptions",
	}
	for _, s := range suffixes {
		if strings.HasSuffix(p, s) {
			return true
		}
	}
	return strings.Contains(p, "/reactions/")
}
