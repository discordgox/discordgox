package discord

import (
	"context"
	"iter"

	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

func cacheMemberSnapshot(ctx context.Context, c *Client, guildID snowflake.ID, data *types.MemberData) *Member {
	if data.GuildID == 0 {
		data.GuildID = guildID
	}
	if c != nil && c.State != nil {
		if data.User != nil {
			_ = c.State.Users.Set(ctx, data.User.ID, *data.User)
			_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: data.GuildID, EntityID: data.User.ID}, *data)
		}
	}
	return c.wrapMember(*data, false)
}

func cacheChannelSnapshot(ctx context.Context, c *Client, data *types.ChannelData) *Channel {
	if c != nil && c.State != nil {
		_ = c.State.Channels.Set(ctx, data.ID, *data)
	}
	return c.wrapChannel(*data, false)
}

func cacheMessageSnapshot(ctx context.Context, c *Client, data *types.MessageData) *Message {
	if c != nil && c.State != nil {
		_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: data.ChannelID, EntityID: data.ID}, *data)
	}
	return c.wrapMessage(*data, false)
}

// Members returns a GuildMemberManager for this guild.
func (g *Guild) Members() GuildMemberManager {
	if g == nil {
		return GuildMemberManager{}
	}
	return GuildMemberManager{c: g.Client, guildID: g.Data.ID}
}

// Threads returns a GuildThreadManager for this guild.
func (g *Guild) Threads() GuildThreadManager {
	if g == nil {
		return GuildThreadManager{}
	}
	return GuildThreadManager{c: g.Client, guildID: g.Data.ID}
}

// Bans returns a GuildBanManager for this guild.
func (g *Guild) Bans() GuildBanManager {
	if g == nil {
		return GuildBanManager{}
	}
	return GuildBanManager{c: g.Client, guildID: g.Data.ID}
}

// Emojis returns a GuildEmojiManager for this guild.
func (g *Guild) Emojis() GuildEmojiManager {
	if g == nil {
		return GuildEmojiManager{}
	}
	return GuildEmojiManager{c: g.Client, guildID: g.Data.ID}
}

// Stickers returns a GuildStickerManager for this guild.
func (g *Guild) Stickers() GuildStickerManager {
	if g == nil {
		return GuildStickerManager{}
	}
	return GuildStickerManager{c: g.Client, guildID: g.Data.ID}
}

// Webhooks returns a GuildWebhookManager for this guild.
func (g *Guild) Webhooks() GuildWebhookManager {
	if g == nil {
		return GuildWebhookManager{}
	}
	return GuildWebhookManager{c: g.Client, guildID: g.Data.ID}
}

// Invites returns a GuildInviteManager for this guild.
func (g *Guild) Invites() GuildInviteManager {
	if g == nil {
		return GuildInviteManager{}
	}
	return GuildInviteManager{c: g.Client, guildID: g.Data.ID}
}

// AutoMod returns a GuildAutoModManager for this guild.
func (g *Guild) AutoMod() GuildAutoModManager {
	if g == nil {
		return GuildAutoModManager{}
	}
	return GuildAutoModManager{c: g.Client, guildID: g.Data.ID}
}

// ScheduledEvents returns a GuildScheduledEventManager for this guild.
func (g *Guild) ScheduledEvents() GuildScheduledEventManager {
	if g == nil {
		return GuildScheduledEventManager{}
	}
	return GuildScheduledEventManager{c: g.Client, guildID: g.Data.ID}
}

// Soundboard returns a GuildSoundboardManager for this guild.
func (g *Guild) Soundboard() GuildSoundboardManager {
	if g == nil {
		return GuildSoundboardManager{}
	}
	return GuildSoundboardManager{c: g.Client, guildID: g.Data.ID}
}

// AuditLogs returns a GuildAuditLogManager for this guild.
func (g *Guild) AuditLogs() GuildAuditLogManager {
	if g == nil {
		return GuildAuditLogManager{}
	}
	return GuildAuditLogManager{c: g.Client, guildID: g.Data.ID}
}

// GuildMemberManager reads, lists, edits, kicks, and updates roles for members in one guild.
type GuildMemberManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached guild member by user ID from Client.State.
func (m GuildMemberManager) Cache(userID Snowflake) (*Member, bool) {
	mem, ok, _ := m.CacheCtx(context.Background(), userID)
	return mem, ok
}

// CacheCtx returns a cached guild member by user ID from Client.State using ctx.
func (m GuildMemberManager) CacheCtx(ctx context.Context, userID Snowflake) (*Member, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return nil, false, nil
	}
	data, ok, err := m.c.State.Members.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: userID,
	})
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	if data.GuildID == 0 {
		data.GuildID = m.guildID
	}
	return m.c.wrapMember(data, false), true, nil
}

// CacheAll returns all cached members currently belonging to this guild.
func (m GuildMemberManager) CacheAll(ctx context.Context) ([]*Member, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	raw, err := m.c.State.GuildMembers(ctx, m.guildID)
	if err != nil {
		return nil, err
	}
	out := make([]*Member, 0, len(raw))
	for _, mem := range raw {
		if mem.GuildID == 0 {
			mem.GuildID = m.guildID
		}
		out = append(out, m.c.wrapMember(mem, false))
	}
	return out, nil
}

// Fetch fetches a guild member from Discord REST and updates Client.State.
func (m GuildMemberManager) Fetch(ctx context.Context, userID Snowflake, opts ...rest.RequestOption) (*Member, error) {
	data, err := m.c.REST.GetGuildMember(ctx, m.guildID, userID, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMemberSnapshot(ctx, m.c, m.guildID, data), nil
}

// List lists guild members via REST and updates Client.State.
func (m GuildMemberManager) List(ctx context.Context, params rest.ListGuildMembersParams, opts ...rest.RequestOption) ([]*Member, error) {
	raw, err := m.c.REST.ListGuildMembers(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Member, 0, len(raw))
	for i := range raw {
		out = append(out, cacheMemberSnapshot(ctx, m.c, m.guildID, &raw[i]))
	}
	return out, nil
}

// Paginate lazily streams guild members across cursor pages as wrapped *Member values.
func (m GuildMemberManager) Paginate(ctx context.Context, params rest.ListGuildMembersParams, opts ...rest.RequestOption) iter.Seq2[*Member, error] {
	return func(yield func(*Member, error) bool) {
		if m.c == nil || m.c.REST == nil {
			return
		}
		for mem, err := range m.c.REST.PaginateGuildMembers(ctx, m.guildID, params, opts...) {
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(cacheMemberSnapshot(ctx, m.c, m.guildID, &mem), nil) {
				return
			}
		}
	}
}

// Search searches guild members whose username or nickname starts with params.Query.
func (m GuildMemberManager) Search(ctx context.Context, params rest.SearchGuildMembersParams, opts ...rest.RequestOption) ([]*Member, error) {
	raw, err := m.c.REST.SearchGuildMembers(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Member, 0, len(raw))
	for i := range raw {
		out = append(out, cacheMemberSnapshot(ctx, m.c, m.guildID, &raw[i]))
	}
	return out, nil
}

// Edit modifies a guild member and updates Client.State.
func (m GuildMemberManager) Edit(ctx context.Context, userID Snowflake, params rest.ModifyGuildMemberParams, opts ...rest.RequestOption) (*Member, error) {
	data, err := m.c.REST.ModifyGuildMember(ctx, m.guildID, userID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheMemberSnapshot(ctx, m.c, m.guildID, data), nil
}

// Kick removes userID from the guild.
func (m GuildMemberManager) Kick(ctx context.Context, userID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.RemoveGuildMember(ctx, m.guildID, userID, opts...)
}

// AddRole assigns roleID to userID.
func (m GuildMemberManager) AddRole(ctx context.Context, userID, roleID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.AddGuildMemberRole(ctx, m.guildID, userID, roleID, opts...)
}

// RemoveRole revokes roleID from userID.
func (m GuildMemberManager) RemoveRole(ctx context.Context, userID, roleID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.RemoveGuildMemberRole(ctx, m.guildID, userID, roleID, opts...)
}

// GuildRoleManager reads, creates, edits, reorders, and deletes roles in one guild.
type GuildRoleManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached role belonging to this guild from Client.State.
func (m GuildRoleManager) Cache(roleID Snowflake) (types.RoleData, bool) {
	r, ok, _ := m.CacheCtx(context.Background(), roleID)
	return r, ok
}

// CacheCtx returns a cached role belonging to this guild from Client.State using ctx.
func (m GuildRoleManager) CacheCtx(ctx context.Context, roleID Snowflake) (types.RoleData, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return types.RoleData{}, false, nil
	}
	r, ok, err := m.c.State.Roles.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: roleID,
	})
	if err != nil {
		return types.RoleData{}, false, err
	}
	if !ok {
		return types.RoleData{}, false, nil
	}
	return r, true, nil
}

// CacheAll returns all cached roles belonging to this guild, falling back to cached GuildData.Roles if empty.
func (m GuildRoleManager) CacheAll(ctx context.Context) ([]types.RoleData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	out, err := m.c.State.GuildRoles(ctx, m.guildID)
	if err == nil && len(out) == 0 {
		if g, ok, gErr := m.c.State.Guilds.Get(ctx, m.guildID); gErr == nil && ok && len(g.Roles) > 0 {
			out = append(out, g.Roles...)
		}
	}
	return out, err
}

// FetchAll fetches all guild roles from REST and updates Client.State.
func (m GuildRoleManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.RoleData, error) {
	roles, err := m.c.REST.GetGuildRoles(ctx, m.guildID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		for _, r := range roles {
			_ = m.c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: r.ID}, r)
		}
	}
	return roles, nil
}

// Fetch retrieves a single guild role via REST and updates Client.State.
func (m GuildRoleManager) Fetch(ctx context.Context, roleID Snowflake, opts ...rest.RequestOption) (*types.RoleData, error) {
	role, err := m.c.REST.GetGuildRole(ctx, m.guildID, roleID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: role.ID}, *role)
	}
	return role, nil
}

// Create creates a new role in the guild and caches it.
func (m GuildRoleManager) Create(ctx context.Context, params rest.RoleParams, opts ...rest.RequestOption) (*types.RoleData, error) {
	role, err := m.c.REST.CreateGuildRole(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: role.ID}, *role)
	}
	return role, nil
}

// CreateBuilder validates b and creates a new role in the guild.
func (m GuildRoleManager) CreateBuilder(ctx context.Context, b *builders.RoleBuilder, opts ...rest.RequestOption) (*types.RoleData, error) {
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return m.Create(ctx, params, opts...)
}

// Edit modifies an existing role and updates Client.State.
func (m GuildRoleManager) Edit(ctx context.Context, roleID Snowflake, params rest.RoleParams, opts ...rest.RequestOption) (*types.RoleData, error) {
	role, err := m.c.REST.ModifyGuildRole(ctx, m.guildID, roleID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: role.ID}, *role)
	}
	return role, nil
}

// EditBuilder validates b and updates roleID.
func (m GuildRoleManager) EditBuilder(ctx context.Context, roleID Snowflake, b *builders.RoleBuilder, opts ...rest.RequestOption) (*types.RoleData, error) {
	params, err := b.Build()
	if err != nil {
		return nil, err
	}
	return m.Edit(ctx, roleID, params, opts...)
}

// SetPositions updates role ordering positions and refreshes cached roles.
func (m GuildRoleManager) SetPositions(ctx context.Context, positions []types.RolePositionEntry, opts ...rest.RequestOption) ([]types.RoleData, error) {
	roles, err := m.c.REST.ModifyGuildRolePositions(ctx, m.guildID, positions, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		for _, r := range roles {
			_ = m.c.State.Roles.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: r.ID}, r)
		}
	}
	return roles, nil
}

// Delete removes roleID from the guild and evicts it from Client.State.
func (m GuildRoleManager) Delete(ctx context.Context, roleID Snowflake, opts ...rest.RequestOption) error {
	if err := m.c.REST.DeleteGuildRole(ctx, m.guildID, roleID, opts...); err != nil {
		return err
	}
	if m.c.State != nil {
		_ = m.c.State.Roles.Delete(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: roleID})
	}
	return nil
}

// MemberCounts fetches approximate member counts per role in the guild.
func (m GuildRoleManager) MemberCounts(ctx context.Context, opts ...rest.RequestOption) (types.GuildRoleMemberCount, error) {
	return m.c.REST.GetGuildRoleMemberCounts(ctx, m.guildID, opts...)
}

// GuildChannelManager reads, creates, and reorders channels in one guild.
type GuildChannelManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached channel belonging to this guild.
func (m GuildChannelManager) Cache(channelID Snowflake) (*Channel, bool) {
	ch, ok, _ := m.CacheCtx(context.Background(), channelID)
	return ch, ok
}

// CacheCtx returns a cached channel belonging to this guild using ctx.
func (m GuildChannelManager) CacheCtx(ctx context.Context, channelID Snowflake) (*Channel, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return nil, false, nil
	}
	ch, ok, err := m.c.State.Channels.Get(ctx, channelID)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	if gid, has := ch.GuildID.Unwrap(); !has || gid != m.guildID {
		return nil, false, nil
	}
	return m.c.wrapChannel(ch, false), true, nil
}

// CacheAll returns all cached channels belonging to this guild.
func (m GuildChannelManager) CacheAll(ctx context.Context) ([]*Channel, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	raw, err := m.c.State.GuildChannels(ctx, m.guildID)
	if err != nil {
		return nil, err
	}
	out := make([]*Channel, 0, len(raw))
	for _, ch := range raw {
		out = append(out, m.c.wrapChannel(ch, false))
	}
	return out, nil
}

// FetchAll fetches all channels of this guild from REST and updates Client.State.
func (m GuildChannelManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]*Channel, error) {
	raw, err := m.c.REST.GetGuildChannels(ctx, m.guildID, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*Channel, 0, len(raw))
	for i := range raw {
		out = append(out, cacheChannelSnapshot(ctx, m.c, &raw[i]))
	}
	return out, nil
}

// Create creates a new channel in the guild and caches it.
func (m GuildChannelManager) Create(ctx context.Context, params rest.CreateGuildChannelParams, opts ...rest.RequestOption) (*Channel, error) {
	data, err := m.c.REST.CreateGuildChannel(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	return cacheChannelSnapshot(ctx, m.c, data), nil
}

// CreateBuilder validates b and creates a new channel in the guild.
func (m GuildChannelManager) CreateBuilder(ctx context.Context, b *builders.ChannelBuilder, opts ...rest.RequestOption) (*Channel, error) {
	params, err := b.BuildCreate()
	if err != nil {
		return nil, err
	}
	return m.Create(ctx, params, opts...)
}

// SetPositions updates channel ordering and parent category assignments.
func (m GuildChannelManager) SetPositions(ctx context.Context, positions []types.ChannelPositionEntry, opts ...rest.RequestOption) error {
	return m.c.REST.ModifyGuildChannelPositions(ctx, m.guildID, positions, opts...)
}

// GuildThreadManager reads cached and active threads across one guild.
type GuildThreadManager struct {
	c       *Client
	guildID Snowflake
}

// CacheAll returns all cached active threads belonging to this guild.
func (m GuildThreadManager) CacheAll(ctx context.Context) ([]*Channel, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	raw, err := m.c.State.GuildChannels(ctx, m.guildID)
	if err != nil {
		return nil, err
	}
	var out []*Channel
	for _, ch := range raw {
		if ch.Type.IsThread() {
			out = append(out, m.c.wrapChannel(ch, false))
		}
	}
	return out, nil
}

// FetchActive fetches all active threads across the guild and caches them.
func (m GuildThreadManager) FetchActive(ctx context.Context, opts ...rest.RequestOption) ([]*Channel, []types.ThreadMemberData, error) {
	res, err := m.c.REST.ListActiveGuildThreads(ctx, m.guildID, opts...)
	if err != nil {
		return nil, nil, err
	}
	threads := make([]*Channel, 0, len(res.Threads))
	for i := range res.Threads {
		threads = append(threads, cacheChannelSnapshot(ctx, m.c, &res.Threads[i]))
	}
	return threads, res.Members, nil
}

// GuildBanManager reads, creates, bulk-creates, and removes bans in one guild.
type GuildBanManager struct {
	c       *Client
	guildID Snowflake
}

// Fetch retrieves ban details for userID.
func (m GuildBanManager) Fetch(ctx context.Context, userID Snowflake, opts ...rest.RequestOption) (*types.GuildBanData, error) {
	return m.c.REST.GetGuildBan(ctx, m.guildID, userID, opts...)
}

// List lists guild bans using cursor pagination params.
func (m GuildBanManager) List(ctx context.Context, params rest.GetGuildBansParams, opts ...rest.RequestOption) ([]types.GuildBanData, error) {
	return m.c.REST.GetGuildBans(ctx, m.guildID, params, opts...)
}

// Paginate lazily iterates across guild bans.
func (m GuildBanManager) Paginate(ctx context.Context, params rest.GetGuildBansParams, opts ...rest.RequestOption) iter.Seq2[types.GuildBanData, error] {
	return m.c.REST.PaginateGuildBans(ctx, m.guildID, params, opts...)
}

// Create bans userID from the guild.
func (m GuildBanManager) Create(ctx context.Context, userID Snowflake, params rest.CreateGuildBanParams, opts ...rest.RequestOption) error {
	return m.c.REST.CreateGuildBan(ctx, m.guildID, userID, params, opts...)
}

// Remove unbans userID from the guild.
func (m GuildBanManager) Remove(ctx context.Context, userID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.RemoveGuildBan(ctx, m.guildID, userID, opts...)
}

// Bulk bans up to 200 users in a single operation.
func (m GuildBanManager) Bulk(ctx context.Context, params rest.BulkGuildBanParams, opts ...rest.RequestOption) (*types.BulkBanResponseData, error) {
	return m.c.REST.BulkGuildBan(ctx, m.guildID, params, opts...)
}

// GuildEmojiManager reads, creates, edits, and deletes custom emojis in one guild.
type GuildEmojiManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached emoji belonging to this guild.
func (m GuildEmojiManager) Cache(emojiID Snowflake) (types.EmojiData, bool) {
	e, ok, _ := m.CacheCtx(context.Background(), emojiID)
	return e, ok
}

// CacheCtx returns a cached emoji belonging to this guild using ctx.
func (m GuildEmojiManager) CacheCtx(ctx context.Context, emojiID Snowflake) (types.EmojiData, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return types.EmojiData{}, false, nil
	}
	e, ok, err := m.c.State.Emojis.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: emojiID,
	})
	if err != nil {
		return types.EmojiData{}, false, err
	}
	if !ok {
		return types.EmojiData{}, false, nil
	}
	return e, true, nil
}

// CacheAll returns all cached emojis belonging to this guild.
func (m GuildEmojiManager) CacheAll(ctx context.Context) ([]types.EmojiData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	return m.c.State.GuildEmojis(ctx, m.guildID)
}

// FetchAll fetches all custom emojis in the guild and caches them.
func (m GuildEmojiManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.EmojiData, error) {
	emojis, err := m.c.REST.ListGuildEmojis(ctx, m.guildID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		for _, e := range emojis {
			if eid, ok := e.ID.Get(); ok && eid != 0 {
				_ = m.c.State.Emojis.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: eid}, e)
			}
		}
	}
	return emojis, nil
}

// Fetch retrieves a single custom emoji and caches it.
func (m GuildEmojiManager) Fetch(ctx context.Context, emojiID Snowflake, opts ...rest.RequestOption) (*types.EmojiData, error) {
	emoji, err := m.c.REST.GetGuildEmoji(ctx, m.guildID, emojiID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		if eid, ok := emoji.ID.Get(); ok && eid != 0 {
			_ = m.c.State.Emojis.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: eid}, *emoji)
		}
	}
	return emoji, nil
}

// Create uploads a new custom emoji to the guild and caches it.
func (m GuildEmojiManager) Create(ctx context.Context, params rest.CreateGuildEmojiParams, opts ...rest.RequestOption) (*types.EmojiData, error) {
	emoji, err := m.c.REST.CreateGuildEmoji(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		if eid, ok := emoji.ID.Get(); ok && eid != 0 {
			_ = m.c.State.Emojis.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: eid}, *emoji)
		}
	}
	return emoji, nil
}

// Edit updates a custom emoji and refreshes Client.State.
func (m GuildEmojiManager) Edit(ctx context.Context, emojiID Snowflake, params rest.ModifyGuildEmojiParams, opts ...rest.RequestOption) (*types.EmojiData, error) {
	emoji, err := m.c.REST.ModifyGuildEmoji(ctx, m.guildID, emojiID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		if eid, ok := emoji.ID.Get(); ok && eid != 0 {
			_ = m.c.State.Emojis.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: eid}, *emoji)
		}
	}
	return emoji, nil
}

// Delete removes a custom emoji from the guild and evicts it from Client.State.
func (m GuildEmojiManager) Delete(ctx context.Context, emojiID Snowflake, opts ...rest.RequestOption) error {
	if err := m.c.REST.DeleteGuildEmoji(ctx, m.guildID, emojiID, opts...); err != nil {
		return err
	}
	if m.c.State != nil {
		_ = m.c.State.Emojis.Delete(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: emojiID})
	}
	return nil
}

// GuildStickerManager lists, fetches, creates, edits, and deletes custom stickers in one guild.
type GuildStickerManager struct {
	c       *Client
	guildID Snowflake
}

// FetchAll lists all custom stickers in this guild from REST.
func (m GuildStickerManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.StickerData, error) {
	return m.c.REST.ListGuildStickers(ctx, m.guildID, opts...)
}

// Fetch retrieves stickerID from this guild via REST.
func (m GuildStickerManager) Fetch(ctx context.Context, stickerID Snowflake, opts ...rest.RequestOption) (*types.StickerData, error) {
	return m.c.REST.GetGuildSticker(ctx, m.guildID, stickerID, opts...)
}

// Create uploads a new custom sticker to this guild via REST.
func (m GuildStickerManager) Create(ctx context.Context, params rest.CreateGuildStickerParams, opts ...rest.RequestOption) (*types.StickerData, error) {
	return m.c.REST.CreateGuildSticker(ctx, m.guildID, params, opts...)
}

// Edit updates stickerID in this guild via REST.
func (m GuildStickerManager) Edit(ctx context.Context, stickerID Snowflake, params rest.ModifyGuildStickerParams, opts ...rest.RequestOption) (*types.StickerData, error) {
	return m.c.REST.ModifyGuildSticker(ctx, m.guildID, stickerID, params, opts...)
}

// Delete removes stickerID from this guild via REST.
func (m GuildStickerManager) Delete(ctx context.Context, stickerID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteGuildSticker(ctx, m.guildID, stickerID, opts...)
}

// GuildWebhookManager lists webhooks in one guild.
type GuildWebhookManager struct {
	c       *Client
	guildID Snowflake
}

// FetchAll lists all webhooks configured in this guild from REST.
func (m GuildWebhookManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.WebhookData, error) {
	return m.c.REST.GetGuildWebhooks(ctx, m.guildID, opts...)
}

// GuildInviteManager lists and deletes invites in one guild.
type GuildInviteManager struct {
	c       *Client
	guildID Snowflake
}

// FetchAll lists all active invites in this guild from REST.
func (m GuildInviteManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.InviteData, error) {
	return m.c.REST.GetGuildInvites(ctx, m.guildID, opts...)
}

// Delete revokes invite code via REST and returns the deleted invite.
func (m GuildInviteManager) Delete(ctx context.Context, code string, opts ...rest.RequestOption) (*types.InviteData, error) {
	return m.c.REST.DeleteInvite(ctx, code, opts...)
}

// GuildAutoModManager lists, fetches, creates, edits, and deletes Auto Moderation rules in one guild.
type GuildAutoModManager struct {
	c       *Client
	guildID Snowflake
}

// FetchAll lists all Auto Moderation rules in this guild from REST.
func (m GuildAutoModManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.AutoModRuleData, error) {
	return m.c.REST.ListAutoModRules(ctx, m.guildID, opts...)
}

// Fetch retrieves Auto Moderation rule ruleID from this guild via REST.
func (m GuildAutoModManager) Fetch(ctx context.Context, ruleID Snowflake, opts ...rest.RequestOption) (*types.AutoModRuleData, error) {
	return m.c.REST.GetAutoModRule(ctx, m.guildID, ruleID, opts...)
}

// Create creates a new Auto Moderation rule in this guild via REST.
func (m GuildAutoModManager) Create(ctx context.Context, params rest.CreateAutoModRuleParams, opts ...rest.RequestOption) (*types.AutoModRuleData, error) {
	return m.c.REST.CreateAutoModRule(ctx, m.guildID, params, opts...)
}

// CreateBuilder validates b and creates a new Auto Moderation rule in this guild.
func (m GuildAutoModManager) CreateBuilder(ctx context.Context, b *builders.AutoModRuleBuilder, opts ...rest.RequestOption) (*types.AutoModRuleData, error) {
	params, err := b.BuildCreate()
	if err != nil {
		return nil, err
	}
	return m.Create(ctx, params, opts...)
}

// Edit updates Auto Moderation rule ruleID in this guild via REST.
func (m GuildAutoModManager) Edit(ctx context.Context, ruleID Snowflake, params rest.ModifyAutoModRuleParams, opts ...rest.RequestOption) (*types.AutoModRuleData, error) {
	return m.c.REST.ModifyAutoModRule(ctx, m.guildID, ruleID, params, opts...)
}

// EditBuilder validates b and updates Auto Moderation rule ruleID.
func (m GuildAutoModManager) EditBuilder(ctx context.Context, ruleID Snowflake, b *builders.AutoModRuleBuilder, opts ...rest.RequestOption) (*types.AutoModRuleData, error) {
	params, err := b.BuildModify()
	if err != nil {
		return nil, err
	}
	return m.Edit(ctx, ruleID, params, opts...)
}

// Delete deletes Auto Moderation rule ruleID from this guild via REST.
func (m GuildAutoModManager) Delete(ctx context.Context, ruleID Snowflake, opts ...rest.RequestOption) error {
	return m.c.REST.DeleteAutoModRule(ctx, m.guildID, ruleID, opts...)
}

// GuildScheduledEventManager reads, creates, edits, deletes, and lists subscribers for scheduled events in one guild.
type GuildScheduledEventManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached scheduled event belonging to this guild from Client.State.
func (m GuildScheduledEventManager) Cache(eventID Snowflake) (types.GuildScheduledEventData, bool) {
	ev, ok, _ := m.CacheCtx(context.Background(), eventID)
	return ev, ok
}

// CacheCtx returns a cached scheduled event belonging to this guild from Client.State using ctx.
func (m GuildScheduledEventManager) CacheCtx(ctx context.Context, eventID Snowflake) (types.GuildScheduledEventData, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return types.GuildScheduledEventData{}, false, nil
	}
	ev, ok, err := m.c.State.ScheduledEvents.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: eventID,
	})
	if err != nil {
		return types.GuildScheduledEventData{}, false, err
	}
	if !ok {
		return types.GuildScheduledEventData{}, false, nil
	}
	return ev, true, nil
}

// CacheAll returns all cached scheduled events belonging to this guild.
func (m GuildScheduledEventManager) CacheAll(ctx context.Context) ([]types.GuildScheduledEventData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	return m.c.State.GuildScheduledEvents(ctx, m.guildID)
}

// FetchAll lists all scheduled events in this guild from REST and updates Client.State.
func (m GuildScheduledEventManager) FetchAll(ctx context.Context, withUserCount bool, opts ...rest.RequestOption) ([]types.GuildScheduledEventData, error) {
	events, err := m.c.REST.ListScheduledEvents(ctx, m.guildID, withUserCount, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		for _, ev := range events {
			_ = m.c.State.ScheduledEvents.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: ev.ID}, ev)
		}
	}
	return events, nil
}

// Fetch retrieves scheduled event eventID via REST and updates Client.State.
func (m GuildScheduledEventManager) Fetch(ctx context.Context, eventID Snowflake, withUserCount bool, opts ...rest.RequestOption) (*types.GuildScheduledEventData, error) {
	ev, err := m.c.REST.GetScheduledEvent(ctx, m.guildID, eventID, withUserCount, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.ScheduledEvents.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: ev.ID}, *ev)
	}
	return ev, nil
}

// Create creates a scheduled event in this guild and caches it.
func (m GuildScheduledEventManager) Create(ctx context.Context, params rest.CreateScheduledEventParams, opts ...rest.RequestOption) (*types.GuildScheduledEventData, error) {
	ev, err := m.c.REST.CreateScheduledEvent(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.ScheduledEvents.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: ev.ID}, *ev)
	}
	return ev, nil
}

// CreateBuilder validates b and creates a scheduled event in this guild.
func (m GuildScheduledEventManager) CreateBuilder(ctx context.Context, b *builders.ScheduledEventBuilder, opts ...rest.RequestOption) (*types.GuildScheduledEventData, error) {
	params, err := b.BuildCreate()
	if err != nil {
		return nil, err
	}
	return m.Create(ctx, params, opts...)
}

// Edit updates scheduled event eventID via REST and refreshes Client.State.
func (m GuildScheduledEventManager) Edit(ctx context.Context, eventID Snowflake, params rest.ModifyScheduledEventParams, opts ...rest.RequestOption) (*types.GuildScheduledEventData, error) {
	ev, err := m.c.REST.ModifyScheduledEvent(ctx, m.guildID, eventID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.ScheduledEvents.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: ev.ID}, *ev)
	}
	return ev, nil
}

// EditBuilder validates b and updates scheduled event eventID.
func (m GuildScheduledEventManager) EditBuilder(ctx context.Context, eventID Snowflake, b *builders.ScheduledEventBuilder, opts ...rest.RequestOption) (*types.GuildScheduledEventData, error) {
	params, err := b.BuildModify()
	if err != nil {
		return nil, err
	}
	return m.Edit(ctx, eventID, params, opts...)
}

// Delete removes scheduled event eventID from this guild and evicts it from Client.State.
func (m GuildScheduledEventManager) Delete(ctx context.Context, eventID Snowflake, opts ...rest.RequestOption) error {
	if err := m.c.REST.DeleteScheduledEvent(ctx, m.guildID, eventID, opts...); err != nil {
		return err
	}
	if m.c.State != nil {
		_ = m.c.State.ScheduledEvents.Delete(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: eventID})
	}
	return nil
}

// FetchUsers lists users subscribed to scheduled event eventID via REST.
func (m GuildScheduledEventManager) FetchUsers(ctx context.Context, eventID Snowflake, params rest.GetScheduledEventUsersParams, opts ...rest.RequestOption) ([]types.ScheduledEventUserData, error) {
	return m.c.REST.GetScheduledEventUsers(ctx, m.guildID, eventID, params, opts...)
}

// PaginateUsers iterates through users subscribed to scheduled event eventID via REST.
func (m GuildScheduledEventManager) PaginateUsers(ctx context.Context, eventID Snowflake, params rest.GetScheduledEventUsersParams, opts ...rest.RequestOption) iter.Seq2[types.ScheduledEventUserData, error] {
	return m.c.REST.PaginateScheduledEventUsers(ctx, m.guildID, eventID, params, opts...)
}

// GuildSoundboardManager reads, creates, edits, deletes, and triggers soundboard sounds in one guild.
type GuildSoundboardManager struct {
	c       *Client
	guildID Snowflake
}

// Cache returns a cached soundboard sound belonging to this guild from Client.State.
func (m GuildSoundboardManager) Cache(soundID Snowflake) (types.SoundboardSoundData, bool) {
	s, ok, _ := m.CacheCtx(context.Background(), soundID)
	return s, ok
}

// CacheCtx returns a cached soundboard sound belonging to this guild from Client.State using ctx.
func (m GuildSoundboardManager) CacheCtx(ctx context.Context, soundID Snowflake) (types.SoundboardSoundData, bool, error) {
	if m.c == nil || m.c.State == nil || m.guildID == 0 {
		return types.SoundboardSoundData{}, false, nil
	}
	s, ok, err := m.c.State.SoundboardSounds.Get(ctx, cache.CompositeKey{
		ScopeID:  m.guildID,
		EntityID: soundID,
	})
	if err != nil {
		return types.SoundboardSoundData{}, false, err
	}
	if !ok {
		return types.SoundboardSoundData{}, false, nil
	}
	return s, true, nil
}

// CacheAll returns all cached soundboard sounds belonging to this guild.
func (m GuildSoundboardManager) CacheAll(ctx context.Context) ([]types.SoundboardSoundData, error) {
	if m.c == nil || m.c.State == nil {
		return nil, nil
	}
	return m.c.State.GuildSoundboardSounds(ctx, m.guildID)
}

// FetchAll lists all soundboard sounds in this guild from REST and updates Client.State.
func (m GuildSoundboardManager) FetchAll(ctx context.Context, opts ...rest.RequestOption) ([]types.SoundboardSoundData, error) {
	sounds, err := m.c.REST.ListGuildSoundboardSounds(ctx, m.guildID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		for _, s := range sounds {
			_ = m.c.State.SoundboardSounds.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: s.SoundID}, s)
		}
	}
	return sounds, nil
}

// Fetch retrieves soundboard sound soundID via REST and updates Client.State.
func (m GuildSoundboardManager) Fetch(ctx context.Context, soundID Snowflake, opts ...rest.RequestOption) (*types.SoundboardSoundData, error) {
	s, err := m.c.REST.GetGuildSoundboardSound(ctx, m.guildID, soundID, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.SoundboardSounds.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: s.SoundID}, *s)
	}
	return s, nil
}

// Create uploads a new soundboard sound to this guild and caches it.
func (m GuildSoundboardManager) Create(ctx context.Context, params rest.CreateSoundboardSoundParams, opts ...rest.RequestOption) (*types.SoundboardSoundData, error) {
	s, err := m.c.REST.CreateGuildSoundboardSound(ctx, m.guildID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.SoundboardSounds.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: s.SoundID}, *s)
	}
	return s, nil
}

// Edit updates soundboard sound soundID via REST and refreshes Client.State.
func (m GuildSoundboardManager) Edit(ctx context.Context, soundID Snowflake, params rest.ModifySoundboardSoundParams, opts ...rest.RequestOption) (*types.SoundboardSoundData, error) {
	s, err := m.c.REST.ModifyGuildSoundboardSound(ctx, m.guildID, soundID, params, opts...)
	if err != nil {
		return nil, err
	}
	if m.c.State != nil {
		_ = m.c.State.SoundboardSounds.Set(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: s.SoundID}, *s)
	}
	return s, nil
}

// Delete removes soundboard sound soundID from this guild and evicts it from Client.State.
func (m GuildSoundboardManager) Delete(ctx context.Context, soundID Snowflake, opts ...rest.RequestOption) error {
	if err := m.c.REST.DeleteGuildSoundboardSound(ctx, m.guildID, soundID, opts...); err != nil {
		return err
	}
	if m.c.State != nil {
		_ = m.c.State.SoundboardSounds.Delete(ctx, cache.CompositeKey{ScopeID: m.guildID, EntityID: soundID})
	}
	return nil
}

// Send plays a soundboard sound in voice channelID via REST.
func (m GuildSoundboardManager) Send(ctx context.Context, channelID Snowflake, params rest.SendSoundboardSoundParams, opts ...rest.RequestOption) error {
	return m.c.REST.SendSoundboardSound(ctx, channelID, params, opts...)
}

// GuildAuditLogManager fetches and paginates audit log entries for one guild.
type GuildAuditLogManager struct {
	c       *Client
	guildID Snowflake
}

// Fetch retrieves a page of audit log entries for this guild via REST.
func (m GuildAuditLogManager) Fetch(ctx context.Context, params rest.GetGuildAuditLogParams, opts ...rest.RequestOption) (*types.AuditLogData, error) {
	return m.c.REST.GetGuildAuditLog(ctx, m.guildID, params, opts...)
}

// Paginate iterates through audit log entries for this guild via REST.
func (m GuildAuditLogManager) Paginate(ctx context.Context, params rest.GetGuildAuditLogParams, opts ...rest.RequestOption) iter.Seq2[types.AuditLogEntryData, error] {
	return m.c.REST.PaginateAuditLog(ctx, m.guildID, params, opts...)
}
