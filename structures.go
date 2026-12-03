package discord

import (
	"context"
	"errors"
	"time"

	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/formatters"
	"github.com/discordgox/discordgox/gateway"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/permissions"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/types"
)

var (
	// ErrNotGuildChannel indicates an operation only valid in guild channels was called on a DM channel.
	ErrNotGuildChannel = errors.New("discord: channel does not belong to a guild")
	// ErrEntityNotCached indicates a required guild or member snapshot is not present in the local cache.
	ErrEntityNotCached = errors.New("discord: required entity is not in cache")
)

// User wraps types.UserData with a back-reference to Client for REST, CDN, and DM helpers.
// Data captures the event/fetch-time snapshot; call Latest() to read live state from Client.State
// or Fetch(ctx) to pull fresh state from Discord REST.
type User struct {
	Client  *Client
	Data    types.UserData
	partial bool
}

func (c *Client) wrapUser(data types.UserData, partial bool) *User {
	return &User{Client: c, Data: data, partial: partial}
}

// ID returns the user Snowflake ID.
func (u *User) ID() Snowflake { return u.Data.ID }

// Username returns the user's username.
func (u *User) Username() string { return u.Data.Username }

// DisplayName returns the user's global display name or username fallback.
func (u *User) DisplayName() string { return u.Data.DisplayName() }

// Bot reports whether the user is a bot account.
func (u *User) Bot() bool { return u.Data.Bot.ValueOr(false) }

// Mention returns a Discord user mention string (<@id>).
func (u *User) Mention() string { return u.Data.ID.UserMention() }

// IsPartial reports whether the user holds incomplete fields.
func (u *User) IsPartial() bool { return u.partial || u.Data.Username == "" }

func (u *User) cdn() *rest.CDN {
	if u.Client != nil && u.Client.REST != nil && u.Client.REST.CDN != nil {
		return u.Client.REST.CDN
	}
	return rest.DefaultCDN()
}

// AvatarURL returns the user's custom avatar URL, or default avatar URL if unset.
func (u *User) AvatarURL(opts *CDNOptions) string {
	hash, _ := u.Data.Avatar.Get()
	return u.cdn().AvatarURL(u.Data.ID, hash, opts)
}

// BannerURL returns the user's profile banner URL, or "" if unset.
func (u *User) BannerURL(opts *CDNOptions) string {
	hash, _ := u.Data.Banner.Get()
	return u.cdn().UserBannerURL(u.Data.ID, hash, opts)
}

// Latest returns the current cached snapshot of this user from Client.State.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (u *User) Latest() (*User, bool) {
	latest, ok, _ := u.LatestCtx(context.Background())
	return latest, ok
}

// LatestCtx returns the current cached snapshot of this user from Client.State using ctx.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (u *User) LatestCtx(ctx context.Context) (*User, bool, error) {
	if u == nil || u.Client == nil || u.Client.Users == nil {
		return nil, false, nil
	}
	return u.Client.Users.CacheCtx(ctx, u.Data.ID)
}

// Fetch refreshes this user from Discord REST and updates the local cache.
func (u *User) Fetch(ctx context.Context, opts ...rest.RequestOption) (*User, error) {
	return u.Client.Users.Fetch(ctx, u.Data.ID, opts...)
}

// CreateDM opens (or retrieves) the DM channel with this user.
func (u *User) CreateDM(ctx context.Context, opts ...rest.RequestOption) (*Channel, error) {
	return u.Client.Users.CreateDM(ctx, u.Data.ID, opts...)
}

// Send opens a DM channel with this user and sends params.
func (u *User) Send(ctx context.Context, params rest.CreateMessageParams, opts ...rest.RequestOption) (*Message, error) {
	ch, err := u.CreateDM(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return ch.Send(ctx, params, opts...)
}

// SendBuilder opens a DM channel with this user and sends the validated MessageBuilder.
func (u *User) SendBuilder(ctx context.Context, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	ch, err := u.CreateDM(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return ch.SendBuilder(ctx, b, opts...)
}

// Guild wraps types.GuildData with Client sub-managers, CDN helpers, and cached lookups.
// Data holds an immutable event/fetch-time snapshot; call Latest() to read live cache state
// or Fetch(ctx) to pull fresh state from Discord REST. Sub-manager handles such as
// Channels(), Roles(), and Members() are zero-allocation value handles over Client.State.
type Guild struct {
	Client  *Client
	Data    types.GuildData
	partial bool
}

func (c *Client) wrapGuild(data types.GuildData, partial bool) *Guild {
	return &Guild{Client: c, Data: data, partial: partial}
}

// ID returns the guild Snowflake ID.
func (g *Guild) ID() Snowflake { return g.Data.ID }

// Name returns the guild name.
func (g *Guild) Name() string { return g.Data.Name }

// OwnerID returns the guild owner's user Snowflake ID.
func (g *Guild) OwnerID() Snowflake { return g.Data.OwnerID }

// IsPartial reports whether the guild holds incomplete fields.
func (g *Guild) IsPartial() bool {
	return g.partial || (!g.Data.Unavailable.ValueOr(false) && g.Data.Name == "")
}

// ShardID returns the Gateway shard index responsible for this guild.
func (g *Guild) ShardID() int {
	if g.Client != nil && g.Client.Gateway != nil {
		return g.Client.Gateway.ShardForGuild(g.Data.ID)
	}
	return 0
}

func (g *Guild) cdn() *rest.CDN {
	if g.Client != nil && g.Client.REST != nil && g.Client.REST.CDN != nil {
		return g.Client.REST.CDN
	}
	return rest.DefaultCDN()
}

// IconURL returns the guild's icon CDN URL, or "" if unset.
func (g *Guild) IconURL(opts *CDNOptions) string {
	hash, _ := g.Data.Icon.Get()
	return g.cdn().GuildIconURL(g.Data.ID, hash, opts)
}

// BannerURL returns the guild's banner CDN URL, or "" if unset.
func (g *Guild) BannerURL(opts *CDNOptions) string {
	hash, _ := g.Data.Banner.Get()
	return g.cdn().GuildBannerURL(g.Data.ID, hash, opts)
}

// SplashURL returns the guild's invite splash CDN URL, or "" if unset.
func (g *Guild) SplashURL(opts *CDNOptions) string {
	hash, _ := g.Data.Splash.Get()
	return g.cdn().GuildSplashURL(g.Data.ID, hash, opts)
}

// Latest returns the current cached snapshot of this guild from Client.State.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (g *Guild) Latest() (*Guild, bool) {
	latest, ok, _ := g.LatestCtx(context.Background())
	return latest, ok
}

// LatestCtx returns the current cached snapshot of this guild from Client.State using ctx.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (g *Guild) LatestCtx(ctx context.Context) (*Guild, bool, error) {
	if g == nil || g.Client == nil || g.Client.Guilds == nil {
		return nil, false, nil
	}
	return g.Client.Guilds.CacheCtx(ctx, g.Data.ID)
}

// Fetch refreshes this guild from Discord REST and updates the local cache.
func (g *Guild) Fetch(ctx context.Context, opts ...rest.RequestOption) (*Guild, error) {
	return g.Client.Guilds.Fetch(ctx, g.Data.ID, opts...)
}

// Edit updates this guild's settings via REST and refreshes the cached snapshot.
func (g *Guild) Edit(ctx context.Context, params rest.ModifyGuildParams, opts ...rest.RequestOption) (*Guild, error) {
	data, err := g.Client.REST.ModifyGuild(ctx, g.Data.ID, params, opts...)
	if err != nil {
		return nil, err
	}
	g.Client.cacheRESTGuild(ctx, *data)
	return g.Client.wrapGuild(*data, false), nil
}

// Delete permanently deletes this guild (bot must be owner) and evicts it from StateCache.
func (g *Guild) Delete(ctx context.Context, opts ...rest.RequestOption) error {
	if err := g.Client.REST.DeleteGuild(ctx, g.Data.ID, opts...); err != nil {
		return err
	}
	if g.Client.State != nil {
		_ = g.Client.State.Guilds.Delete(ctx, g.Data.ID)
	}
	return nil
}

// Leave removes the current bot user from this guild and evicts it from StateCache.
func (g *Guild) Leave(ctx context.Context, opts ...rest.RequestOption) error {
	if err := g.Client.REST.LeaveGuild(ctx, g.Data.ID, opts...); err != nil {
		return err
	}
	if g.Client.State != nil {
		_ = g.Client.State.Guilds.Delete(ctx, g.Data.ID)
	}
	return nil
}

// Shard returns the Gateway shard responsible for this guild, if initialized.
func (g *Guild) Shard() (*gateway.Shard, bool) {
	if g == nil || g.Client == nil || g.Client.Gateway == nil {
		return nil, false
	}
	return g.Client.Gateway.Shard(g.ShardID())
}

// RequestMembers issues a Gateway Opcode 8 member chunk request for this guild.
func (g *Guild) RequestMembers(ctx context.Context, req MemberChunkRequest) (*MemberChunkResult, error) {
	return g.Client.RequestGuildMembers(ctx, g.Data.ID, req)
}

// Channels returns a zero-allocation value-type sub-manager for this guild's channels.
func (g *Guild) Channels() GuildChannelManager {
	if g == nil {
		return GuildChannelManager{}
	}
	return GuildChannelManager{c: g.Client, guildID: g.Data.ID}
}

// Roles returns a zero-allocation value-type sub-manager for this guild's roles.
func (g *Guild) Roles() GuildRoleManager {
	if g == nil {
		return GuildRoleManager{}
	}
	return GuildRoleManager{c: g.Client, guildID: g.Data.ID}
}

// Member wraps types.MemberData with Guild/User/CDN/Permissions helpers.
// Data holds an immutable snapshot; call Latest() to read live state from Client.State
// or Fetch(ctx) to synchronize with Discord REST.
type Member struct {
	Client  *Client
	Data    types.MemberData
	partial bool
}

func (c *Client) wrapMember(data types.MemberData, partial bool) *Member {
	return &Member{Client: c, Data: data, partial: partial}
}

// GuildID returns the guild Snowflake ID for this membership.
func (m *Member) GuildID() Snowflake { return m.Data.GuildID }

// IsPartial reports whether the member lacks full guild membership data.
func (m *Member) IsPartial() bool { return m.partial || m.Data.JoinedAt.IsZero() }

// UserID returns the member's user Snowflake ID, or 0 if User is nil.
func (m *Member) UserID() Snowflake {
	if m.Data.User != nil {
		return m.Data.User.ID
	}
	return 0
}

// User returns the member's wrapped User, or nil if User is absent.
func (m *Member) User() *User {
	if m.Data.User != nil {
		return m.Client.wrapUser(*m.Data.User, m.Data.User.Username == "")
	}
	return nil
}

// DisplayName returns the member's guild nickname when set, otherwise the user's DisplayName.
func (m *Member) DisplayName() string {
	if nick, ok := m.Data.Nick.Get(); ok && nick != "" {
		return nick
	}
	if m.Data.User != nil {
		return m.Data.User.DisplayName()
	}
	return ""
}

// Mention returns a Discord user mention string (<@id>) for the member.
func (m *Member) Mention() string {
	return m.UserID().UserMention()
}

// AvatarURL returns the guild-specific member avatar if set, falling back to the global user avatar.
func (m *Member) AvatarURL(opts *CDNOptions) string {
	cdn := rest.DefaultCDN()
	if m.Client != nil && m.Client.REST != nil && m.Client.REST.CDN != nil {
		cdn = m.Client.REST.CDN
	}
	uid := m.UserID()
	if hash, ok := m.Data.Avatar.Get(); ok && hash != "" && m.Data.GuildID != 0 {
		return cdn.MemberAvatarURL(m.Data.GuildID, uid, hash, opts)
	}
	if m.Data.User != nil {
		hash, _ := m.Data.User.Avatar.Get()
		return cdn.AvatarURL(uid, hash, opts)
	}
	return cdn.DefaultAvatarURL(uid)
}

// Permissions computes the member's base guild permissions from cached guild/role state.
func (m *Member) Permissions(ctx context.Context) (Permissions, error) {
	if m.Data.GuildID == 0 {
		return 0, ErrNotGuildChannel
	}
	g, ok, err := m.Client.State.Guilds.Get(ctx, m.Data.GuildID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrEntityNotCached
	}
	guildWrapped := m.Client.wrapGuild(g, false)
	roles, err := guildWrapped.Roles().CacheAll(ctx)
	if err != nil {
		return 0, err
	}
	if len(roles) == 0 && len(g.Roles) > 0 {
		roles = g.Roles
	}
	roleInputs := make([]permissions.RoleInput, 0, len(roles))
	for _, r := range roles {
		roleInputs = append(roleInputs, permissions.RoleInput{
			ID:          r.ID,
			Permissions: r.Permissions,
		})
	}
	var disabledUntil *time.Time
	if t, ok := m.Data.CommunicationDisabledUntil.Get(); ok {
		disabledUntil = &t
	}
	return permissions.ComputeBasePermissions(g.ID, g.OwnerID, roleInputs, permissions.MemberInput{
		UserID:                     m.UserID(),
		RoleIDs:                    m.Data.Roles,
		CommunicationDisabledUntil: disabledUntil,
	}), nil
}

// Latest returns the current cached snapshot of this member from Client.State.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (m *Member) Latest() (*Member, bool) {
	latest, ok, _ := m.LatestCtx(context.Background())
	return latest, ok
}

// LatestCtx returns the current cached snapshot of this member from Client.State using ctx.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (m *Member) LatestCtx(ctx context.Context) (*Member, bool, error) {
	if m == nil || m.Client == nil || m.Client.State == nil {
		return nil, false, nil
	}
	data, ok, err := m.Client.State.Members.Get(ctx, cache.CompositeKey{
		ScopeID:  m.GuildID(),
		EntityID: m.UserID(),
	})
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	return m.Client.wrapMember(data, false), true, nil
}

// Fetch retrieves fresh member state from Discord REST and updates Client.State.
func (m *Member) Fetch(ctx context.Context, opts ...rest.RequestOption) (*Member, error) {
	data, err := m.Client.REST.GetGuildMember(ctx, m.GuildID(), m.UserID(), opts...)
	if err != nil {
		return nil, err
	}
	return m.cacheMemberData(ctx, data), nil
}

func (m *Member) cacheMemberData(ctx context.Context, data *types.MemberData) *Member {
	data.GuildID = m.GuildID()
	uid := m.UserID()
	if uid == 0 && data.User != nil {
		uid = data.User.ID
	}
	if m.Client.State != nil {
		if data.User != nil {
			_ = m.Client.State.Users.Set(ctx, data.User.ID, *data.User)
		}
		_ = m.Client.State.Members.Set(ctx, cache.CompositeKey{
			ScopeID:  data.GuildID,
			EntityID: uid,
		}, *data)
	}
	return m.Client.wrapMember(*data, false)
}

// Edit modifies this guild member via REST and caches the updated snapshot.
func (m *Member) Edit(ctx context.Context, params rest.ModifyGuildMemberParams, opts ...rest.RequestOption) (*Member, error) {
	data, err := m.Client.REST.ModifyGuildMember(ctx, m.GuildID(), m.UserID(), params, opts...)
	if err != nil {
		return nil, err
	}
	return m.cacheMemberData(ctx, data), nil
}

// SetNickname updates the member's guild nickname (passing "" clears the nickname).
func (m *Member) SetNickname(ctx context.Context, nick string, opts ...rest.RequestOption) (*Member, error) {
	nickVal := option.Null[string]()
	if nick != "" {
		nickVal = option.Value(nick)
	}
	return m.Edit(ctx, rest.ModifyGuildMemberParams{Nick: nickVal}, opts...)
}

// Kick removes this member from the guild.
func (m *Member) Kick(ctx context.Context, opts ...rest.RequestOption) error {
	return m.Client.REST.RemoveGuildMember(ctx, m.GuildID(), m.UserID(), opts...)
}

// Ban bans this member from the guild.
func (m *Member) Ban(ctx context.Context, params rest.CreateGuildBanParams, opts ...rest.RequestOption) error {
	return m.Client.REST.CreateGuildBan(ctx, m.GuildID(), m.UserID(), params, opts...)
}

// Timeout applies a communication timeout for duration (durations <= 0 clear any active timeout).
func (m *Member) Timeout(ctx context.Context, duration time.Duration, opts ...rest.RequestOption) (*Member, error) {
	until := option.Null[time.Time]()
	if duration > 0 {
		until = option.Value(time.Now().UTC().Add(duration))
	}
	return m.Edit(ctx, rest.ModifyGuildMemberParams{CommunicationDisabledUntil: until}, opts...)
}

// ClearTimeout removes an active communication timeout on this member.
func (m *Member) ClearTimeout(ctx context.Context, opts ...rest.RequestOption) (*Member, error) {
	return m.Edit(ctx, rest.ModifyGuildMemberParams{
		CommunicationDisabledUntil: option.Null[time.Time](),
	}, opts...)
}

// MoveTo moves the connected member to another voice/stage channel.
func (m *Member) MoveTo(ctx context.Context, channelID Snowflake, opts ...rest.RequestOption) (*Member, error) {
	return m.Edit(ctx, rest.ModifyGuildMemberParams{
		ChannelID: option.Value(channelID),
	}, opts...)
}

// DisconnectVoice disconnects the member from their current voice/stage channel.
func (m *Member) DisconnectVoice(ctx context.Context, opts ...rest.RequestOption) (*Member, error) {
	return m.Edit(ctx, rest.ModifyGuildMemberParams{
		ChannelID: option.Null[Snowflake](),
	}, opts...)
}

// VoiceState returns the member's cached VoiceStateData from Client.State, if present.
func (m *Member) VoiceState() (types.VoiceStateData, bool) {
	if m == nil || m.Client == nil || m.Client.State == nil {
		return types.VoiceStateData{}, false
	}
	vs, ok, err := m.Client.State.VoiceStates.Get(context.Background(), cache.CompositeKey{
		ScopeID:  m.GuildID(),
		EntityID: m.UserID(),
	})
	if err != nil || !ok {
		return types.VoiceStateData{}, false
	}
	return vs, true
}

// Presence returns the member's cached PresenceUpdateData from Client.State, if present.
func (m *Member) Presence() (types.PresenceUpdateData, bool) {
	if m == nil || m.Client == nil || m.Client.State == nil {
		return types.PresenceUpdateData{}, false
	}
	p, ok, err := m.Client.State.Presences.Get(context.Background(), cache.CompositeKey{
		ScopeID:  m.GuildID(),
		EntityID: m.UserID(),
	})
	if err != nil || !ok {
		return types.PresenceUpdateData{}, false
	}
	return p, true
}

// Channel wraps types.ChannelData with REST messaging, sub-managers, permissions, and collectors.
// Data holds an immutable snapshot; call Latest() to read live state from Client.State
// or Fetch(ctx) to synchronize with Discord REST.
type Channel struct {
	Client  *Client
	Data    types.ChannelData
	partial bool
}

func (c *Client) wrapChannel(data types.ChannelData, partial bool) *Channel {
	return &Channel{Client: c, Data: data, partial: partial}
}

// ID returns the channel Snowflake ID.
func (ch *Channel) ID() Snowflake { return ch.Data.ID }

// Type returns the Discord channel type.
func (ch *Channel) Type() types.ChannelType { return ch.Data.Type }

// GuildID returns the parent guild Snowflake ID, if this is a guild channel.
func (ch *Channel) GuildID() (Snowflake, bool) { return ch.Data.GuildID.Unwrap() }

// Name returns the channel name, or "" if unset.
func (ch *Channel) Name() string { name, _ := ch.Data.Name.Get(); return name }

// Topic returns the channel topic, or "" if unset.
func (ch *Channel) Topic() string { topic, _ := ch.Data.Topic.Get(); return topic }

// Mention returns a Discord channel mention string (<#id>).
func (ch *Channel) Mention() string { return ch.Data.ID.ChannelMention() }

// IsThread reports whether the channel is a thread type.
func (ch *Channel) IsThread() bool { return ch.Data.Type.IsThread() }

// IsDM reports whether the channel is a DM or Group DM channel.
func (ch *Channel) IsDM() bool {
	return ch.Data.Type == types.ChannelTypeDM || ch.Data.Type == types.ChannelTypeGroupDM
}

// IsPartial reports whether the channel holds incomplete fields.
func (ch *Channel) IsPartial() bool {
	return ch.partial || (ch.Data.Type == 0 && !ch.Data.Name.IsValue() && !ch.Data.GuildID.IsSome() && len(ch.Data.Recipients) == 0)
}

// Fetch refreshes this channel from Discord REST and updates the local cache.
func (ch *Channel) Fetch(ctx context.Context, opts ...rest.RequestOption) (*Channel, error) {
	return ch.Client.Channels.Fetch(ctx, ch.Data.ID, opts...)
}

// Guild returns the parent guild if cached, or fetches it from REST.
func (ch *Channel) Guild(ctx context.Context) (*Guild, error) {
	gid, ok := ch.GuildID()
	if !ok || gid == 0 {
		return nil, ErrNotGuildChannel
	}
	if g, ok, err := ch.Client.Guilds.CacheCtx(ctx, gid); err != nil {
		return nil, err
	} else if ok {
		return g, nil
	}
	return ch.Client.Guilds.Fetch(ctx, gid)
}

// Send creates and sends a message to this channel.
func (ch *Channel) Send(ctx context.Context, params rest.CreateMessageParams, opts ...rest.RequestOption) (*Message, error) {
	return ch.Client.Messages.Send(ctx, ch.Data.ID, params, opts...)
}

// SendContent sends a plain text message to this channel.
func (ch *Channel) SendContent(ctx context.Context, content string, opts ...rest.RequestOption) (*Message, error) {
	return ch.Client.Messages.SendContent(ctx, ch.Data.ID, content, opts...)
}

// SendBuilder validates b and sends it to this channel.
func (ch *Channel) SendBuilder(ctx context.Context, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	return ch.Client.Messages.SendBuilder(ctx, ch.Data.ID, b, opts...)
}

// Edit modifies this channel's settings and updates the cache.
func (ch *Channel) Edit(ctx context.Context, params rest.ModifyChannelParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := ch.Client.REST.ModifyChannel(ctx, ch.Data.ID, params, opts...)
	if err != nil {
		return nil, err
	}
	_ = ch.Client.State.Channels.Set(ctx, data.ID, *data)
	return ch.Client.wrapChannel(*data, false), nil
}

// Delete deletes this channel or closes this DM channel.
func (ch *Channel) Delete(ctx context.Context, opts ...rest.RequestOption) (*Channel, error) {
	data, err := ch.Client.REST.DeleteChannel(ctx, ch.Data.ID, opts...)
	if err != nil {
		return nil, err
	}
	_ = ch.Client.State.Channels.Delete(ctx, ch.Data.ID)
	return ch.Client.wrapChannel(*data, false), nil
}

// TriggerTyping triggers the typing indicator in this channel.
func (ch *Channel) TriggerTyping(ctx context.Context, opts ...rest.RequestOption) error {
	return ch.Client.REST.TriggerTyping(ctx, ch.Data.ID, opts...)
}

// Latest returns the current cached snapshot of this channel from Client.State.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (ch *Channel) Latest() (*Channel, bool) {
	latest, ok, _ := ch.LatestCtx(context.Background())
	return latest, ok
}

// LatestCtx returns the current cached snapshot of this channel from Client.State using ctx.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (ch *Channel) LatestCtx(ctx context.Context) (*Channel, bool, error) {
	if ch == nil || ch.Client == nil || ch.Client.Channels == nil {
		return nil, false, nil
	}
	return ch.Client.Channels.CacheCtx(ctx, ch.Data.ID)
}

// BulkDelete deletes 2-100 messages younger than 14 days in bulk.
func (ch *Channel) BulkDelete(ctx context.Context, messageIDs []Snowflake, opts ...rest.RequestOption) error {
	return ch.Client.REST.BulkDeleteMessages(ctx, ch.Data.ID, messageIDs, opts...)
}

// Follow subscribes targetChannelID to announcements published in this channel.
func (ch *Channel) Follow(ctx context.Context, targetChannelID Snowflake, opts ...rest.RequestOption) (*types.FollowedChannelData, error) {
	return ch.Client.REST.FollowAnnouncementChannel(ctx, ch.Data.ID, targetChannelID, opts...)
}

// StartThread starts a standalone public or private thread in this channel and caches it.
func (ch *Channel) StartThread(ctx context.Context, params rest.StartThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := ch.Client.REST.StartThreadWithoutMessage(ctx, ch.Data.ID, params, opts...)
	if err != nil {
		return nil, err
	}
	if ch.Client.State != nil {
		_ = ch.Client.State.Channels.Set(ctx, data.ID, *data)
	}
	return ch.Client.wrapChannel(*data, false), nil
}

// StartForumThread creates a new post/thread in a Forum or Media channel and caches it.
func (ch *Channel) StartForumThread(ctx context.Context, params rest.StartForumThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := ch.Client.REST.StartThreadInForumOrMedia(ctx, ch.Data.ID, params, opts...)
	if err != nil {
		return nil, err
	}
	if ch.Client.State != nil {
		_ = ch.Client.State.Channels.Set(ctx, data.ID, *data)
	}
	return ch.Client.wrapChannel(*data, false), nil
}

// PermissionsFor computes the effective channel permissions for userID using cached
// guild, role, member, and channel overwrite state.
func (ch *Channel) PermissionsFor(ctx context.Context, userID Snowflake) (Permissions, error) {
	gid, ok := ch.GuildID()
	if !ok || gid == 0 {
		return 0, ErrNotGuildChannel
	}
	m, ok, err := ch.Client.State.Members.Get(ctx, cache.CompositeKey{ScopeID: gid, EntityID: userID})
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrEntityNotCached
	}
	return ch.PermissionsForMember(ctx, ch.Client.wrapMember(m, false))
}

// PermissionsForMember computes the effective channel permissions for member using
// cached guild/role state and ch.Data.PermissionOverwrites.
func (ch *Channel) PermissionsForMember(ctx context.Context, member *Member) (Permissions, error) {
	gid, ok := ch.GuildID()
	if !ok || gid == 0 {
		return 0, ErrNotGuildChannel
	}
	g, ok, err := ch.Client.State.Guilds.Get(ctx, gid)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrEntityNotCached
	}
	guildWrapped := ch.Client.wrapGuild(g, false)
	roles, err := guildWrapped.Roles().CacheAll(ctx)
	if err != nil {
		return 0, err
	}
	if len(roles) == 0 && len(g.Roles) > 0 {
		roles = g.Roles
	}
	roleInputs := make([]permissions.RoleInput, 0, len(roles))
	for _, r := range roles {
		roleInputs = append(roleInputs, permissions.RoleInput{
			ID:          r.ID,
			Permissions: r.Permissions,
		})
	}
	overwrites := ch.Data.PermissionOverwrites
	if len(overwrites) == 0 {
		if pid, ok := ch.Data.ParentID.Get(); ok && pid != 0 {
			if parent, found, perr := ch.Client.State.Channels.Get(ctx, pid); perr == nil && found {
				overwrites = parent.PermissionOverwrites
			}
		}
	}
	ovInputs := make([]permissions.OverwriteInput, 0, len(overwrites))
	for _, ov := range overwrites {
		ovInputs = append(ovInputs, permissions.OverwriteInput{
			ID:    ov.ID,
			Type:  permissions.OverwriteType(ov.Type),
			Allow: ov.Allow,
			Deny:  ov.Deny,
		})
	}
	var disabledUntil *time.Time
	if t, ok := member.Data.CommunicationDisabledUntil.Get(); ok {
		disabledUntil = &t
	}
	memberInput := permissions.MemberInput{
		UserID:                     member.UserID(),
		RoleIDs:                    member.Data.Roles,
		CommunicationDisabledUntil: disabledUntil,
	}
	if ch.IsThread() {
		return permissions.ComputeThreadPermissions(
			gid,
			g.OwnerID,
			roleInputs,
			memberInput,
			ovInputs,
			time.Now(),
		), nil
	}
	return permissions.ComputeChannelPermissions(
		gid,
		g.OwnerID,
		roleInputs,
		memberInput,
		ovInputs,
		time.Now(),
	), nil
}

func composeFilter[E any](userFilter func(E) bool, match func(E) bool) func(E) bool {
	return func(ev E) bool {
		if !match(ev) {
			return false
		}
		if userFilter != nil {
			return userFilter(ev)
		}
		return true
	}
}

func collectEvent[E any](c *Client, ctx context.Context, opts collectors.Options[E], match func(E) bool) *collectors.Collector[E] {
	opts.Filter = composeFilter(opts.Filter, match)
	return collectors.New(ctx, opts, func(push func(E) bool) func() {
		return On(c, func(ev E) {
			push(ev)
		})
	})
}

func awaitEvent[E any](c *Client, ctx context.Context, opts collectors.Options[E], match func(E) bool) (E, error) {
	opts.Max = 1
	opts.Filter = composeFilter(opts.Filter, match)
	items, err := collectors.Await(ctx, opts, func(push func(E) bool) func() {
		return On(c, func(ev E) {
			push(ev)
		})
	})
	if err != nil {
		var zero E
		return zero, err
	}
	if len(items) == 0 {
		var zero E
		return zero, collectors.ErrStopped
	}
	return items[0], nil
}

// CollectMessages returns a live collector for messages created in this channel.
func (ch *Channel) CollectMessages(ctx context.Context, opts collectors.Options[*MessageCreateEvent]) *collectors.Collector[*MessageCreateEvent] {
	return collectEvent(ch.Client, ctx, opts, func(ev *MessageCreateEvent) bool {
		return ev != nil && ev.Message != nil && ev.Data.ChannelID == ch.Data.ID
	})
}

// AwaitMessage waits for a single message matching opts in this channel.
func (ch *Channel) AwaitMessage(ctx context.Context, opts collectors.Options[*MessageCreateEvent]) (*MessageCreateEvent, error) {
	return awaitEvent(ch.Client, ctx, opts, func(ev *MessageCreateEvent) bool {
		return ev != nil && ev.Message != nil && ev.Data.ChannelID == ch.Data.ID
	})
}

// CollectComponents returns a live collector for component interactions inside this channel.
func (ch *Channel) CollectComponents(ctx context.Context, opts collectors.Options[*Interaction]) *collectors.Collector[*Interaction] {
	return collectEvent(ch.Client, ctx, opts, func(i *Interaction) bool {
		return i != nil && i.Data.Type == types.InteractionTypeMessageComponent && i.ChannelID() == ch.Data.ID
	})
}

// AwaitComponent waits for a single component interaction inside this channel.
func (ch *Channel) AwaitComponent(ctx context.Context, opts collectors.Options[*Interaction]) (*Interaction, error) {
	return awaitEvent(ch.Client, ctx, opts, func(i *Interaction) bool {
		return i != nil && i.Data.Type == types.InteractionTypeMessageComponent && i.ChannelID() == ch.Data.ID
	})
}

// Message wraps types.MessageData with REST, reply, reaction, and collector methods.
type Message struct {
	Client  *Client
	Data    types.MessageData
	partial bool
}

func (c *Client) wrapMessage(data types.MessageData, partial bool) *Message {
	return &Message{Client: c, Data: data, partial: partial}
}

// ID returns the message Snowflake ID.
func (m *Message) ID() Snowflake { return m.Data.ID }

// ChannelID returns the channel Snowflake ID where this message was sent.
func (m *Message) ChannelID() Snowflake { return m.Data.ChannelID }

// GuildID returns the guild Snowflake ID where this message was sent, if any.
func (m *Message) GuildID() (Snowflake, bool) { return m.Data.GuildID.Unwrap() }

// Content returns the raw message content string.
func (m *Message) Content() string { return m.Data.Content }

// IsPartial reports whether the message holds incomplete fields.
func (m *Message) IsPartial() bool {
	return m.partial || m.Data.Author == nil || m.Data.Timestamp.IsZero()
}

// URL returns the canonical Discord jump link to this message.
func (m *Message) URL() string {
	return formatters.MessageURL(m.Data.GuildID.ValueOr(0), m.Data.ChannelID, m.Data.ID)
}

// Author returns a wrapped User if present on the message payload.
func (m *Message) Author() *User {
	if m.Data.Author == nil {
		return nil
	}
	return m.Client.wrapUser(*m.Data.Author, m.Data.Author.Username == "")
}

// Member returns a wrapped Member if present on the message (with User attached when available).
func (m *Message) Member() *Member {
	if m.Data.Member == nil {
		return nil
	}
	md := *m.Data.Member
	if md.GuildID == 0 {
		md.GuildID = m.Data.GuildID.ValueOr(0)
	}
	if md.User == nil && m.Data.Author != nil {
		u := *m.Data.Author
		md.User = &u
	}
	return m.Client.wrapMember(md, md.JoinedAt.IsZero())
}

// Channel returns the cached channel if present, or fetches it from REST.
func (m *Message) Channel(ctx context.Context) (*Channel, error) {
	if ch, ok, err := m.Client.Channels.CacheCtx(ctx, m.Data.ChannelID); err != nil {
		return nil, err
	} else if ok {
		return ch, nil
	}
	return m.Client.Channels.Fetch(ctx, m.Data.ChannelID)
}

// Guild returns the parent guild if cached, or fetches it from REST.
func (m *Message) Guild(ctx context.Context) (*Guild, error) {
	gid, ok := m.GuildID()
	if !ok || gid == 0 {
		return nil, ErrNotGuildChannel
	}
	if g, ok, err := m.Client.Guilds.CacheCtx(ctx, gid); err != nil {
		return nil, err
	} else if ok {
		return g, nil
	}
	return m.Client.Guilds.Fetch(ctx, gid)
}

// Latest returns the current cached snapshot of this message from Client.State.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (m *Message) Latest() (*Message, bool) {
	latest, ok, _ := m.LatestCtx(context.Background())
	return latest, ok
}

// LatestCtx returns the current cached snapshot of this message from Client.State using ctx.
// The receiver's Data field remains an immutable event/fetch-time snapshot.
func (m *Message) LatestCtx(ctx context.Context) (*Message, bool, error) {
	if m == nil || m.Client == nil || m.Client.Messages == nil {
		return nil, false, nil
	}
	return m.Client.Messages.CacheCtx(ctx, m.Data.ChannelID, m.Data.ID)
}

// Fetch refreshes this message from Discord REST and updates the local cache.
func (m *Message) Fetch(ctx context.Context, opts ...rest.RequestOption) (*Message, error) {
	return m.Client.Messages.Fetch(ctx, m.Data.ChannelID, m.Data.ID, opts...)
}

// Reply sends a message referencing this message in the same channel.
func (m *Message) Reply(ctx context.Context, params rest.CreateMessageParams, opts ...rest.RequestOption) (*Message, error) {
	if params.MessageReference == nil {
		ref := &types.MessageReferenceData{
			Type:      option.Some(types.MessageReferenceDefault),
			MessageID: option.Some(m.Data.ID),
			ChannelID: option.Some(m.Data.ChannelID),
		}
		if gid, ok := m.GuildID(); ok {
			ref.GuildID = option.Some(gid)
		}
		params.MessageReference = ref
	}
	return m.Client.Messages.Send(ctx, m.Data.ChannelID, params, opts...)
}

// ReplyContent sends a plain text reply referencing this message.
func (m *Message) ReplyContent(ctx context.Context, content string, opts ...rest.RequestOption) (*Message, error) {
	return m.Reply(ctx, rest.CreateMessageParams{
		Content: option.Some(content),
	}, opts...)
}

// ReplyBuilder validates b, sets this message as reply target if not already set, and sends it.
func (m *Message) ReplyBuilder(ctx context.Context, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return m.Reply(ctx, params, opts...)
}

// Edit modifies this message in place via REST and caches the result.
func (m *Message) Edit(ctx context.Context, params rest.EditMessageParams, opts ...rest.RequestOption) (*Message, error) {
	return m.Client.Messages.Edit(ctx, m.Data.ChannelID, m.Data.ID, params, opts...)
}

// EditContent replaces the text content of this message.
func (m *Message) EditContent(ctx context.Context, content string, opts ...rest.RequestOption) (*Message, error) {
	return m.Edit(ctx, rest.EditMessageParams{
		Content: option.Value(content),
	}, opts...)
}

// EditBuilder validates b and applies the edit to this message.
func (m *Message) EditBuilder(ctx context.Context, b *builders.MessageBuilder, opts ...rest.RequestOption) (*Message, error) {
	params, err := b.BuildEdit()
	if err != nil {
		return nil, err
	}
	return m.Edit(ctx, params, opts...)
}

// Delete deletes this message from its channel.
func (m *Message) Delete(ctx context.Context, opts ...rest.RequestOption) error {
	return m.Client.Messages.Delete(ctx, m.Data.ChannelID, m.Data.ID, opts...)
}

// React adds the bot's reaction (e.g. "👍" or "name:id") to this message.
func (m *Message) React(ctx context.Context, emoji string, opts ...rest.RequestOption) error {
	return m.Client.REST.CreateReaction(ctx, m.Data.ChannelID, m.Data.ID, emoji, opts...)
}

// Unreact removes the bot's reaction from this message.
func (m *Message) Unreact(ctx context.Context, emoji string, opts ...rest.RequestOption) error {
	return m.Client.REST.DeleteOwnReaction(ctx, m.Data.ChannelID, m.Data.ID, emoji, opts...)
}

// EndPoll immediately closes an active poll on this message.
func (m *Message) EndPoll(ctx context.Context, opts ...rest.RequestOption) (*Message, error) {
	data, err := m.Client.REST.EndPoll(ctx, m.Data.ChannelID, m.Data.ID, opts...)
	if err != nil {
		return nil, err
	}
	_ = m.Client.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: data.ChannelID, EntityID: data.ID}, *data)
	return m.Client.wrapMessage(*data, false), nil
}

// Pin pins this message in its channel.
func (m *Message) Pin(ctx context.Context, opts ...rest.RequestOption) error {
	return m.Client.REST.PinMessage(ctx, m.Data.ChannelID, m.Data.ID, opts...)
}

// Unpin unpins this message from its channel.
func (m *Message) Unpin(ctx context.Context, opts ...rest.RequestOption) error {
	return m.Client.REST.UnpinMessage(ctx, m.Data.ChannelID, m.Data.ID, opts...)
}

// Crosspost publishes this message from an announcement channel to following channels.
func (m *Message) Crosspost(ctx context.Context, opts ...rest.RequestOption) (*Message, error) {
	data, err := m.Client.REST.CrosspostMessage(ctx, m.Data.ChannelID, m.Data.ID, opts...)
	if err != nil {
		return nil, err
	}
	if m.Client.State != nil {
		_ = m.Client.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: data.ChannelID, EntityID: data.ID}, *data)
	}
	return m.Client.wrapMessage(*data, false), nil
}

// StartThread creates a public thread attached to this message and caches the thread channel.
func (m *Message) StartThread(ctx context.Context, params rest.StartThreadParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := m.Client.REST.StartThreadFromMessage(ctx, m.Data.ChannelID, m.Data.ID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.Client.State != nil {
		_ = m.Client.State.Channels.Set(ctx, data.ID, *data)
	}
	return m.Client.wrapChannel(*data, false), nil
}

func (m *Message) matchComponent(i *Interaction) bool {
	return i != nil && i.Data.Type == types.InteractionTypeMessageComponent && i.Data.Message != nil && i.Data.Message.ID == m.Data.ID
}

func (m *Message) matchReactionAdd(ev *ReactionAddEvent) bool {
	return ev != nil && ev.ChannelID == m.Data.ChannelID && ev.MessageID == m.Data.ID
}

// CollectComponents collects component interactions (buttons/selects) targeting this message.
func (m *Message) CollectComponents(ctx context.Context, opts collectors.Options[*Interaction]) *collectors.Collector[*Interaction] {
	return collectEvent(m.Client, ctx, opts, m.matchComponent)
}

// AwaitComponent waits for a single component interaction targeting this message.
func (m *Message) AwaitComponent(ctx context.Context, opts collectors.Options[*Interaction]) (*Interaction, error) {
	return awaitEvent(m.Client, ctx, opts, m.matchComponent)
}

// CollectReactions collects reactions added to this message.
func (m *Message) CollectReactions(ctx context.Context, opts collectors.Options[*ReactionAddEvent]) *collectors.Collector[*ReactionAddEvent] {
	return collectEvent(m.Client, ctx, opts, m.matchReactionAdd)
}

// AwaitReaction waits for a single reaction added to this message.
func (m *Message) AwaitReaction(ctx context.Context, opts collectors.Options[*ReactionAddEvent]) (*ReactionAddEvent, error) {
	return awaitEvent(m.Client, ctx, opts, m.matchReactionAdd)
}
