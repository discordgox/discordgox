package cache

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
)

// EntityConfig configures either a Policy or a custom Store backend for one entity cache.
type EntityConfig[K comparable, V any] struct {
	Policy Policy[K, V]
	Store  Store[K, V]
}

func (e EntityConfig[K, V]) resolve(entityName string, fallback metrics.Recorder) Store[K, V] {
	if e.Store != nil {
		return e.Store
	}
	p := e.Policy
	if p.EntityName == "" {
		p.EntityName = entityName
	}
	if p.Metrics == nil {
		p.Metrics = fallback
	}
	return NewStore(p)
}

// Config configures the backing stores for StateCache.
type Config struct {
	Metrics          metrics.Recorder
	Guilds           EntityConfig[snowflake.ID, types.GuildData]
	Channels         EntityConfig[snowflake.ID, types.ChannelData]
	Users            EntityConfig[snowflake.ID, types.UserData]
	Members          EntityConfig[CompositeKey, types.MemberData]
	Roles            EntityConfig[CompositeKey, types.RoleData]
	Emojis           EntityConfig[CompositeKey, types.EmojiData]
	Messages         EntityConfig[CompositeKey, types.MessageData]
	VoiceStates      EntityConfig[CompositeKey, types.VoiceStateData]
	Presences        EntityConfig[CompositeKey, types.PresenceUpdateData]
	StageInstances   EntityConfig[snowflake.ID, types.StageInstanceData]
	ScheduledEvents  EntityConfig[CompositeKey, types.GuildScheduledEventData]
	SoundboardSounds EntityConfig[CompositeKey, types.SoundboardSoundData]
}

// DefaultConfig returns balanced defaults: unlimited structural guild state
// plus bounded LRU caches for Users (50k), Members (100k), Presences (50k), and Messages (10k, 30m TTL).
func DefaultConfig() Config {
	return Config{
		Users: EntityConfig[snowflake.ID, types.UserData]{
			Policy: Policy[snowflake.ID, types.UserData]{MaxSize: 50_000},
		},
		Members: EntityConfig[CompositeKey, types.MemberData]{
			Policy: Policy[CompositeKey, types.MemberData]{MaxSize: 100_000},
		},
		Messages: EntityConfig[CompositeKey, types.MessageData]{
			Policy: Policy[CompositeKey, types.MessageData]{
				MaxSize: 10_000,
				TTL:     30 * time.Minute,
			},
		},
		Presences: EntityConfig[CompositeKey, types.PresenceUpdateData]{
			Policy: Policy[CompositeKey, types.PresenceUpdateData]{MaxSize: 50_000},
		},
	}
}

// MinimalConfig caches structural guild/channel/role/voice metadata while disabling
// high-volume Users, Members, Messages, and Presences stores.
func MinimalConfig() Config {
	return Config{
		Users: EntityConfig[snowflake.ID, types.UserData]{
			Policy: Policy[snowflake.ID, types.UserData]{Disabled: true},
		},
		Members: EntityConfig[CompositeKey, types.MemberData]{
			Policy: Policy[CompositeKey, types.MemberData]{Disabled: true},
		},
		Messages: EntityConfig[CompositeKey, types.MessageData]{
			Policy: Policy[CompositeKey, types.MessageData]{Disabled: true},
		},
		Presences: EntityConfig[CompositeKey, types.PresenceUpdateData]{
			Policy: Policy[CompositeKey, types.PresenceUpdateData]{Disabled: true},
		},
	}
}

// DisabledConfig disables all in-memory entity stores.
func DisabledConfig() Config {
	return Config{
		Guilds:           EntityConfig[snowflake.ID, types.GuildData]{Policy: Policy[snowflake.ID, types.GuildData]{Disabled: true}},
		Channels:         EntityConfig[snowflake.ID, types.ChannelData]{Policy: Policy[snowflake.ID, types.ChannelData]{Disabled: true}},
		Users:            EntityConfig[snowflake.ID, types.UserData]{Policy: Policy[snowflake.ID, types.UserData]{Disabled: true}},
		Members:          EntityConfig[CompositeKey, types.MemberData]{Policy: Policy[CompositeKey, types.MemberData]{Disabled: true}},
		Roles:            EntityConfig[CompositeKey, types.RoleData]{Policy: Policy[CompositeKey, types.RoleData]{Disabled: true}},
		Emojis:           EntityConfig[CompositeKey, types.EmojiData]{Policy: Policy[CompositeKey, types.EmojiData]{Disabled: true}},
		Messages:         EntityConfig[CompositeKey, types.MessageData]{Policy: Policy[CompositeKey, types.MessageData]{Disabled: true}},
		VoiceStates:      EntityConfig[CompositeKey, types.VoiceStateData]{Policy: Policy[CompositeKey, types.VoiceStateData]{Disabled: true}},
		Presences:        EntityConfig[CompositeKey, types.PresenceUpdateData]{Policy: Policy[CompositeKey, types.PresenceUpdateData]{Disabled: true}},
		StageInstances:   EntityConfig[snowflake.ID, types.StageInstanceData]{Policy: Policy[snowflake.ID, types.StageInstanceData]{Disabled: true}},
		ScheduledEvents:  EntityConfig[CompositeKey, types.GuildScheduledEventData]{Policy: Policy[CompositeKey, types.GuildScheduledEventData]{Disabled: true}},
		SoundboardSounds: EntityConfig[CompositeKey, types.SoundboardSoundData]{Policy: Policy[CompositeKey, types.SoundboardSoundData]{Disabled: true}},
	}
}

// StateCache maintains typed Discord entity stores synchronized with Gateway dispatch events.
type StateCache struct {
	SelfUserID        atomic.Uint64
	SelfApplicationID atomic.Uint64
	Guilds            Store[snowflake.ID, types.GuildData]
	Channels          Store[snowflake.ID, types.ChannelData]
	Users             Store[snowflake.ID, types.UserData]
	Members           Store[CompositeKey, types.MemberData]
	Roles             Store[CompositeKey, types.RoleData]
	Emojis            Store[CompositeKey, types.EmojiData]
	Messages          Store[CompositeKey, types.MessageData]
	VoiceStates       Store[CompositeKey, types.VoiceStateData]
	Presences         Store[CompositeKey, types.PresenceUpdateData]
	StageInstances    Store[snowflake.ID, types.StageInstanceData]
	ScheduledEvents   Store[CompositeKey, types.GuildScheduledEventData]
	SoundboardSounds  Store[CompositeKey, types.SoundboardSoundData]
}

func resolveIndexed[K comparable, V any](cfg EntityConfig[K, V], name string, fallback metrics.Recorder, scopeOf func(K, V) (snowflake.ID, bool)) Store[K, V] {
	st := cfg.resolve(name, fallback)
	if _, isNoop := st.(NoopStore[K, V]); isNoop {
		return st
	}
	if _, isScoped := st.(ScopedStore[K, V]); isScoped {
		return st
	}
	return newScopeIndexedStore(st, scopeOf)
}

func compositeScope[V any](k CompositeKey, _ V) (snowflake.ID, bool) {
	return k.ScopeID, k.ScopeID != 0
}

func channelScope(_ snowflake.ID, ch types.ChannelData) (snowflake.ID, bool) {
	return ch.GuildID.Unwrap()
}

func stageInstanceScope(_ snowflake.ID, st types.StageInstanceData) (snowflake.ID, bool) {
	return st.GuildID, st.GuildID != 0
}

func deleteByScope[K comparable, V any](
	ctx context.Context,
	st Store[K, V],
	scopeID snowflake.ID,
	fallback func(K, V, time.Time) bool,
) (int, error) {
	if sd, ok := st.(ScopedDeleter); ok {
		return sd.DeleteByScope(ctx, scopeID)
	}
	return st.Sweep(ctx, fallback)
}

// NewStateCache constructs a StateCache initialized from cfg.
func NewStateCache(cfg Config) *StateCache {
	return &StateCache{
		Guilds:           cfg.Guilds.resolve("guilds", cfg.Metrics),
		Channels:         resolveIndexed(cfg.Channels, "channels", cfg.Metrics, channelScope),
		Users:            cfg.Users.resolve("users", cfg.Metrics),
		Members:          resolveIndexed(cfg.Members, "members", cfg.Metrics, compositeScope[types.MemberData]),
		Roles:            resolveIndexed(cfg.Roles, "roles", cfg.Metrics, compositeScope[types.RoleData]),
		Emojis:           resolveIndexed(cfg.Emojis, "emojis", cfg.Metrics, compositeScope[types.EmojiData]),
		Messages:         resolveIndexed(cfg.Messages, "messages", cfg.Metrics, compositeScope[types.MessageData]),
		VoiceStates:      resolveIndexed(cfg.VoiceStates, "voice_states", cfg.Metrics, compositeScope[types.VoiceStateData]),
		Presences:        resolveIndexed(cfg.Presences, "presences", cfg.Metrics, compositeScope[types.PresenceUpdateData]),
		StageInstances:   resolveIndexed(cfg.StageInstances, "stage_instances", cfg.Metrics, stageInstanceScope),
		ScheduledEvents:  resolveIndexed(cfg.ScheduledEvents, "scheduled_events", cfg.Metrics, compositeScope[types.GuildScheduledEventData]),
		SoundboardSounds: resolveIndexed(cfg.SoundboardSounds, "soundboard_sounds", cfg.Metrics, compositeScope[types.SoundboardSoundData]),
	}
}

// GuildRoles returns all cached roles belonging to guildID in O(guild_roles) time when indexed.
func (s *StateCache) GuildRoles(ctx context.Context, guildID snowflake.ID) ([]types.RoleData, error) {
	if idx, ok := s.Roles.(ScopedStore[CompositeKey, types.RoleData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.RoleData
	err := s.Roles.Range(ctx, func(k CompositeKey, r types.RoleData) bool {
		if k.ScopeID == guildID {
			out = append(out, r)
		}
		return true
	})
	return out, err
}

// GuildChannels returns all cached channels belonging to guildID in O(guild_channels) time when indexed.
func (s *StateCache) GuildChannels(ctx context.Context, guildID snowflake.ID) ([]types.ChannelData, error) {
	if idx, ok := s.Channels.(ScopedStore[snowflake.ID, types.ChannelData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.ChannelData
	err := s.Channels.Range(ctx, func(_ snowflake.ID, ch types.ChannelData) bool {
		if gid, has := ch.GuildID.Unwrap(); has && gid == guildID {
			out = append(out, ch)
		}
		return true
	})
	return out, err
}

// GuildMembers returns all cached members belonging to guildID in O(guild_members) time when indexed.
func (s *StateCache) GuildMembers(ctx context.Context, guildID snowflake.ID) ([]types.MemberData, error) {
	if idx, ok := s.Members.(ScopedStore[CompositeKey, types.MemberData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.MemberData
	err := s.Members.Range(ctx, func(k CompositeKey, m types.MemberData) bool {
		if k.ScopeID == guildID {
			out = append(out, m)
		}
		return true
	})
	return out, err
}

// GuildEmojis returns all cached emojis belonging to guildID in O(guild_emojis) time when indexed.
func (s *StateCache) GuildEmojis(ctx context.Context, guildID snowflake.ID) ([]types.EmojiData, error) {
	if idx, ok := s.Emojis.(ScopedStore[CompositeKey, types.EmojiData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.EmojiData
	err := s.Emojis.Range(ctx, func(k CompositeKey, e types.EmojiData) bool {
		if k.ScopeID == guildID {
			out = append(out, e)
		}
		return true
	})
	return out, err
}

// GuildScheduledEvents returns all cached scheduled events belonging to guildID in O(guild_events) time when indexed.
func (s *StateCache) GuildScheduledEvents(ctx context.Context, guildID snowflake.ID) ([]types.GuildScheduledEventData, error) {
	if idx, ok := s.ScheduledEvents.(ScopedStore[CompositeKey, types.GuildScheduledEventData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.GuildScheduledEventData
	err := s.ScheduledEvents.Range(ctx, func(k CompositeKey, ev types.GuildScheduledEventData) bool {
		if k.ScopeID == guildID {
			out = append(out, ev)
		}
		return true
	})
	return out, err
}

// GuildSoundboardSounds returns all cached soundboard sounds belonging to guildID in O(guild_sounds) time when indexed.
func (s *StateCache) GuildSoundboardSounds(ctx context.Context, guildID snowflake.ID) ([]types.SoundboardSoundData, error) {
	if idx, ok := s.SoundboardSounds.(ScopedStore[CompositeKey, types.SoundboardSoundData]); ok {
		return idx.GetByScope(ctx, guildID)
	}
	var out []types.SoundboardSoundData
	err := s.SoundboardSounds.Range(ctx, func(k CompositeKey, snd types.SoundboardSoundData) bool {
		if k.ScopeID == guildID {
			out = append(out, snd)
		}
		return true
	})
	return out, err
}

// ChannelMessages returns all cached messages belonging to channelID in O(channel_messages) time when indexed.
func (s *StateCache) ChannelMessages(ctx context.Context, channelID snowflake.ID) ([]types.MessageData, error) {
	if idx, ok := s.Messages.(ScopedStore[CompositeKey, types.MessageData]); ok {
		return idx.GetByScope(ctx, channelID)
	}
	var out []types.MessageData
	err := s.Messages.Range(ctx, func(k CompositeKey, msg types.MessageData) bool {
		if k.ScopeID == channelID {
			out = append(out, msg)
		}
		return true
	})
	return out, err
}

// ApplyGatewayEvent parses an Opcode 0 DISPATCH payload and updates the relevant stores.
func (s *StateCache) ApplyGatewayEvent(ctx context.Context, eventType string, data jsontext.Value) error {
	switch eventType {
	case "READY":
		var ready types.ReadyDispatchData
		if err := jsonv2.Unmarshal(data, &ready); err != nil {
			return fmt.Errorf("cache: decode READY: %w", err)
		}
		s.SelfUserID.Store(uint64(ready.User.ID))
		if ready.Application != nil && ready.Application.ID != 0 {
			s.SelfApplicationID.Store(uint64(ready.Application.ID))
		}
		return s.Users.Set(ctx, ready.User.ID, ready.User)

	case "USER_UPDATE":
		var u types.UserData
		if err := jsonv2.Unmarshal(data, &u); err != nil {
			return fmt.Errorf("cache: decode USER_UPDATE: %w", err)
		}
		return s.Users.Set(ctx, u.ID, u)

	case "GUILD_CREATE", "GUILD_UPDATE":
		var g types.GuildData
		if err := jsonv2.Unmarshal(data, &g); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.upsertGuild(ctx, g, eventType == "GUILD_CREATE")

	case "GUILD_DELETE":
		var ug types.UnavailableGuild
		if err := jsonv2.Unmarshal(data, &ug); err != nil {
			return fmt.Errorf("cache: decode GUILD_DELETE: %w", err)
		}
		if ug.Unavailable.ValueOr(false) {
			if existing, ok, err := s.Guilds.Get(ctx, ug.ID); err != nil {
				return err
			} else if ok {
				existing.Unavailable = option.Some(true)
				return s.Guilds.Set(ctx, ug.ID, existing)
			}
			return nil
		}
		if err := s.Guilds.Delete(ctx, ug.ID); err != nil {
			return err
		}
		// Clean up guild-scoped entities when permanently removed from the guild.
		_, _ = deleteByScope(ctx, s.Roles, ug.ID, func(k CompositeKey, _ types.RoleData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.Emojis, ug.ID, func(k CompositeKey, _ types.EmojiData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.Members, ug.ID, func(k CompositeKey, _ types.MemberData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.VoiceStates, ug.ID, func(k CompositeKey, _ types.VoiceStateData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.Presences, ug.ID, func(k CompositeKey, _ types.PresenceUpdateData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.ScheduledEvents, ug.ID, func(k CompositeKey, _ types.GuildScheduledEventData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.SoundboardSounds, ug.ID, func(k CompositeKey, _ types.SoundboardSoundData, _ time.Time) bool { return k.ScopeID == ug.ID })
		_, _ = deleteByScope(ctx, s.StageInstances, ug.ID, func(_ snowflake.ID, st types.StageInstanceData, _ time.Time) bool { return st.GuildID == ug.ID })
		_, chanDel := s.Channels.(ScopedDeleter)
		_, msgDel := s.Messages.(ScopedDeleter)
		if chanDel && !isNoopStore(s.Channels) && msgDel {
			if guildChannels, err := s.GuildChannels(ctx, ug.ID); err == nil {
				for _, ch := range guildChannels {
					_, _ = deleteByScope(ctx, s.Messages, ch.ID, func(k CompositeKey, _ types.MessageData, _ time.Time) bool {
						return k.ScopeID == ch.ID
					})
				}
			}
			_, _ = deleteByScope(ctx, s.Channels, ug.ID, func(_ snowflake.ID, ch types.ChannelData, _ time.Time) bool {
				gid, ok := ch.GuildID.Unwrap()
				return ok && gid == ug.ID
			})
		} else {
			var deletedChannelIDs map[snowflake.ID]struct{}
			_, _ = s.Channels.Sweep(ctx, func(_ snowflake.ID, ch types.ChannelData, _ time.Time) bool {
				gid, ok := ch.GuildID.Unwrap()
				if ok && gid == ug.ID {
					if deletedChannelIDs == nil {
						deletedChannelIDs = make(map[snowflake.ID]struct{})
					}
					deletedChannelIDs[ch.ID] = struct{}{}
					return true
				}
				return false
			})
			_, _ = s.Messages.Sweep(ctx, func(k CompositeKey, msg types.MessageData, _ time.Time) bool {
				if gid, ok := msg.GuildID.Unwrap(); ok && gid == ug.ID {
					return true
				}
				_, inDeletedChan := deletedChannelIDs[k.ScopeID]
				return inDeletedChan
			})
		}
		return nil

	case "CHANNEL_CREATE", "CHANNEL_UPDATE", "THREAD_CREATE", "THREAD_UPDATE":
		var ch types.ChannelData
		if err := jsonv2.Unmarshal(data, &ch); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.Channels.Set(ctx, ch.ID, ch)

	case "CHANNEL_DELETE", "THREAD_DELETE":
		var ch types.ChannelData
		if err := jsonv2.Unmarshal(data, &ch); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		if err := s.Channels.Delete(ctx, ch.ID); err != nil {
			return err
		}
		_, _ = deleteByScope(ctx, s.Messages, ch.ID, func(k CompositeKey, _ types.MessageData, _ time.Time) bool {
			return k.ScopeID == ch.ID
		})
		return nil

	case "GUILD_MEMBER_ADD":
		var m types.MemberData
		if err := jsonv2.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("cache: decode GUILD_MEMBER_ADD: %w", err)
		}
		return s.upsertMember(ctx, m)

	case "GUILD_MEMBER_UPDATE":
		var m types.MemberData
		if err := jsonv2.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("cache: decode GUILD_MEMBER_UPDATE: %w", err)
		}
		if m.User != nil {
			if existing, ok, err := s.Members.Get(ctx, CompositeKey{ScopeID: m.GuildID, EntityID: m.User.ID}); err == nil && ok {
				if m.JoinedAt.IsZero() {
					m.JoinedAt = existing.JoinedAt
				}
			}
		}
		return s.upsertMember(ctx, m)

	case "GUILD_MEMBER_REMOVE":
		var payload struct {
			GuildID snowflake.ID   `json:"guild_id"`
			User    types.UserData `json:"user"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode GUILD_MEMBER_REMOVE: %w", err)
		}
		return s.Members.Delete(ctx, CompositeKey{ScopeID: payload.GuildID, EntityID: payload.User.ID})

	case "GUILD_ROLE_CREATE", "GUILD_ROLE_UPDATE":
		var payload struct {
			GuildID snowflake.ID   `json:"guild_id"`
			Role    types.RoleData `json:"role"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.Roles.Set(ctx, CompositeKey{ScopeID: payload.GuildID, EntityID: payload.Role.ID}, payload.Role)

	case "GUILD_ROLE_DELETE":
		var payload struct {
			GuildID snowflake.ID `json:"guild_id"`
			RoleID  snowflake.ID `json:"role_id"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode GUILD_ROLE_DELETE: %w", err)
		}
		return s.Roles.Delete(ctx, CompositeKey{ScopeID: payload.GuildID, EntityID: payload.RoleID})

	case "GUILD_EMOJIS_UPDATE":
		var payload struct {
			GuildID snowflake.ID      `json:"guild_id"`
			Emojis  []types.EmojiData `json:"emojis"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode GUILD_EMOJIS_UPDATE: %w", err)
		}
		_, _ = deleteByScope(ctx, s.Emojis, payload.GuildID, func(k CompositeKey, _ types.EmojiData, _ time.Time) bool {
			return k.ScopeID == payload.GuildID
		})
		for _, em := range payload.Emojis {
			if eid, ok := em.ID.Get(); ok && eid != 0 {
				if err := s.Emojis.Set(ctx, CompositeKey{ScopeID: payload.GuildID, EntityID: eid}, em); err != nil {
					return err
				}
			}
		}
		return nil

	case "MESSAGE_CREATE":
		var msg types.MessageData
		if err := jsonv2.Unmarshal(data, &msg); err != nil {
			return fmt.Errorf("cache: decode MESSAGE_CREATE: %w", err)
		}
		if msg.Author != nil {
			_ = s.Users.Set(ctx, msg.Author.ID, *msg.Author)
		}
		return s.Messages.Set(ctx, CompositeKey{ScopeID: msg.ChannelID, EntityID: msg.ID}, msg)

	case "MESSAGE_UPDATE":
		return s.applyMessageUpdate(ctx, data)

	case "MESSAGE_DELETE":
		var payload struct {
			ID        snowflake.ID `json:"id"`
			ChannelID snowflake.ID `json:"channel_id"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode MESSAGE_DELETE: %w", err)
		}
		return s.Messages.Delete(ctx, CompositeKey{ScopeID: payload.ChannelID, EntityID: payload.ID})

	case "MESSAGE_DELETE_BULK":
		var payload struct {
			IDs       []snowflake.ID `json:"ids"`
			ChannelID snowflake.ID   `json:"channel_id"`
		}
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode MESSAGE_DELETE_BULK: %w", err)
		}
		for _, id := range payload.IDs {
			if err := s.Messages.Delete(ctx, CompositeKey{ScopeID: payload.ChannelID, EntityID: id}); err != nil {
				return err
			}
		}
		return nil

	case "VOICE_STATE_UPDATE":
		var vs types.VoiceStateData
		if err := jsonv2.Unmarshal(data, &vs); err != nil {
			return fmt.Errorf("cache: decode VOICE_STATE_UPDATE: %w", err)
		}
		gid, _ := vs.GuildID.Unwrap()
		key := CompositeKey{ScopeID: gid, EntityID: vs.UserID}
		if chID, ok := vs.ChannelID.Get(); !ok || chID == 0 {
			return s.VoiceStates.Delete(ctx, key)
		}
		if vs.Member != nil {
			vs.Member.GuildID = gid
			_ = s.upsertMember(ctx, *vs.Member)
		}
		return s.VoiceStates.Set(ctx, key, vs)

	case "GUILD_MEMBERS_CHUNK":
		var chunk types.GuildMembersChunkData
		if err := jsonv2.Unmarshal(data, &chunk); err != nil {
			return fmt.Errorf("cache: decode GUILD_MEMBERS_CHUNK: %w", err)
		}
		for _, m := range chunk.Members {
			m.GuildID = chunk.GuildID
			_ = s.upsertMember(ctx, m)
		}
		for _, p := range chunk.Presences {
			p.GuildID = chunk.GuildID
			_ = s.Presences.Set(ctx, CompositeKey{ScopeID: chunk.GuildID, EntityID: p.User.ID}, p)
		}
		return nil

	case "THREAD_LIST_SYNC":
		var syncData types.ThreadListSyncData
		if err := jsonv2.Unmarshal(data, &syncData); err != nil {
			return fmt.Errorf("cache: decode THREAD_LIST_SYNC: %w", err)
		}
		for _, th := range syncData.Threads {
			th.GuildID = option.Some(syncData.GuildID)
			if err := s.Channels.Set(ctx, th.ID, th); err != nil {
				return err
			}
		}
		return nil

	case "CHANNEL_PINS_UPDATE":
		var pins types.ChannelPinsUpdateData
		if err := jsonv2.Unmarshal(data, &pins); err != nil {
			return fmt.Errorf("cache: decode CHANNEL_PINS_UPDATE: %w", err)
		}
		if ch, ok, err := s.Channels.Get(ctx, pins.ChannelID); err != nil {
			return err
		} else if ok {
			ch.LastPinTimestamp = pins.LastPinTimestamp
			return s.Channels.Set(ctx, ch.ID, ch)
		}
		return nil

	case "GUILD_BAN_ADD":
		var ban types.GuildBanEventData
		if err := jsonv2.Unmarshal(data, &ban); err != nil {
			return fmt.Errorf("cache: decode GUILD_BAN_ADD: %w", err)
		}
		key := CompositeKey{ScopeID: ban.GuildID, EntityID: ban.User.ID}
		_ = s.Members.Delete(ctx, key)
		return s.VoiceStates.Delete(ctx, key)

	case "GUILD_STICKERS_UPDATE":
		var payload types.GuildStickersUpdateData
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode GUILD_STICKERS_UPDATE: %w", err)
		}
		if g, ok, err := s.Guilds.Get(ctx, payload.GuildID); err != nil {
			return err
		} else if ok {
			g.Stickers = payload.Stickers
			return s.Guilds.Set(ctx, g.ID, g)
		}
		return nil

	case "PRESENCE_UPDATE":
		var p types.PresenceUpdateData
		if err := jsonv2.Unmarshal(data, &p); err != nil {
			return fmt.Errorf("cache: decode PRESENCE_UPDATE: %w", err)
		}
		return s.Presences.Set(ctx, CompositeKey{ScopeID: p.GuildID, EntityID: p.User.ID}, p)

	case "STAGE_INSTANCE_CREATE", "STAGE_INSTANCE_UPDATE":
		var st types.StageInstanceData
		if err := jsonv2.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.StageInstances.Set(ctx, st.ChannelID, st)

	case "STAGE_INSTANCE_DELETE":
		var st types.StageInstanceData
		if err := jsonv2.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("cache: decode STAGE_INSTANCE_DELETE: %w", err)
		}
		return s.StageInstances.Delete(ctx, st.ChannelID)

	case "GUILD_SCHEDULED_EVENT_CREATE", "GUILD_SCHEDULED_EVENT_UPDATE":
		var ev types.GuildScheduledEventData
		if err := jsonv2.Unmarshal(data, &ev); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.ScheduledEvents.Set(ctx, CompositeKey{ScopeID: ev.GuildID, EntityID: ev.ID}, ev)

	case "GUILD_SCHEDULED_EVENT_DELETE":
		var ev types.GuildScheduledEventData
		if err := jsonv2.Unmarshal(data, &ev); err != nil {
			return fmt.Errorf("cache: decode GUILD_SCHEDULED_EVENT_DELETE: %w", err)
		}
		return s.ScheduledEvents.Delete(ctx, CompositeKey{ScopeID: ev.GuildID, EntityID: ev.ID})

	case "GUILD_SOUNDBOARD_SOUND_CREATE", "GUILD_SOUNDBOARD_SOUND_UPDATE":
		var sound types.SoundboardSoundData
		if err := jsonv2.Unmarshal(data, &sound); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		return s.SoundboardSounds.Set(ctx, CompositeKey{ScopeID: sound.GuildID.ValueOr(0), EntityID: sound.SoundID}, sound)

	case "GUILD_SOUNDBOARD_SOUND_DELETE":
		var del types.GuildSoundboardSoundDeleteData
		if err := jsonv2.Unmarshal(data, &del); err != nil {
			return fmt.Errorf("cache: decode GUILD_SOUNDBOARD_SOUND_DELETE: %w", err)
		}
		return s.SoundboardSounds.Delete(ctx, CompositeKey{ScopeID: del.GuildID, EntityID: del.SoundID})

	case "GUILD_SOUNDBOARD_SOUNDS_UPDATE", "SOUNDBOARD_SOUNDS":
		var payload types.SoundboardSoundsDispatchData
		if err := jsonv2.Unmarshal(data, &payload); err != nil {
			return fmt.Errorf("cache: decode %s: %w", eventType, err)
		}
		_, _ = deleteByScope(ctx, s.SoundboardSounds, payload.GuildID, func(k CompositeKey, _ types.SoundboardSoundData, _ time.Time) bool {
			return k.ScopeID == payload.GuildID
		})
		for _, sound := range payload.SoundboardSounds {
			gid := sound.GuildID.ValueOr(payload.GuildID)
			if err := s.SoundboardSounds.Set(ctx, CompositeKey{ScopeID: gid, EntityID: sound.SoundID}, sound); err != nil {
				return err
			}
		}
		return nil

	default:
		return nil
	}
}

func (s *StateCache) upsertGuild(ctx context.Context, g types.GuildData, reconcile bool) error {
	roles := g.Roles
	emojis := g.Emojis
	channels := g.Channels
	threads := g.Threads
	members := g.Members
	voiceStates := g.VoiceStates
	presences := g.Presences
	stageInstances := g.StageInstances
	scheduledEvents := g.GuildScheduledEvents
	soundboardSounds := g.SoundboardSounds

	if existing, ok, err := s.Guilds.Get(ctx, g.ID); err == nil && ok {
		if !g.MemberCount.IsSome() {
			g.MemberCount = existing.MemberCount
		}
	}

	g.Roles = nil
	g.Emojis = nil
	g.Channels = nil
	g.Threads = nil
	g.Members = nil
	g.VoiceStates = nil
	g.Presences = nil
	g.StageInstances = nil
	g.GuildScheduledEvents = nil
	g.SoundboardSounds = nil

	if err := s.Guilds.Set(ctx, g.ID, g); err != nil {
		return err
	}

	var incomingRoles map[snowflake.ID]struct{}
	if reconcile {
		incomingRoles = make(map[snowflake.ID]struct{}, len(roles))
	}
	for _, r := range roles {
		if reconcile {
			incomingRoles[r.ID] = struct{}{}
		}
		_ = s.Roles.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: r.ID}, r)
	}
	if reconcile {
		if cachedRoles, err := s.GuildRoles(ctx, g.ID); err == nil {
			for _, r := range cachedRoles {
				if _, keep := incomingRoles[r.ID]; !keep {
					_ = s.Roles.Delete(ctx, CompositeKey{ScopeID: g.ID, EntityID: r.ID})
				}
			}
		}
	}

	var incomingEmojis map[snowflake.ID]struct{}
	if reconcile {
		incomingEmojis = make(map[snowflake.ID]struct{}, len(emojis))
	}
	for _, em := range emojis {
		if eid, ok := em.ID.Get(); ok && eid != 0 {
			if reconcile {
				incomingEmojis[eid] = struct{}{}
			}
			_ = s.Emojis.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: eid}, em)
		}
	}
	if reconcile {
		if cachedEmojis, err := s.GuildEmojis(ctx, g.ID); err == nil {
			for _, em := range cachedEmojis {
				if eid, ok := em.ID.Get(); ok && eid != 0 {
					if _, keep := incomingEmojis[eid]; !keep {
						_ = s.Emojis.Delete(ctx, CompositeKey{ScopeID: g.ID, EntityID: eid})
					}
				}
			}
		}
	}
	var incomingChannels map[snowflake.ID]struct{}
	if reconcile {
		incomingChannels = make(map[snowflake.ID]struct{}, len(channels)+len(threads))
	}
	for _, ch := range channels {
		ch.GuildID = option.Some(g.ID)
		if reconcile {
			incomingChannels[ch.ID] = struct{}{}
		}
		_ = s.Channels.Set(ctx, ch.ID, ch)
	}
	for _, th := range threads {
		th.GuildID = option.Some(g.ID)
		if reconcile {
			incomingChannels[th.ID] = struct{}{}
		}
		_ = s.Channels.Set(ctx, th.ID, th)
	}
	if reconcile {
		if cachedChannels, err := s.GuildChannels(ctx, g.ID); err == nil {
			for _, ch := range cachedChannels {
				if _, keep := incomingChannels[ch.ID]; !keep {
					_ = s.Channels.Delete(ctx, ch.ID)
				}
			}
		}
	}
	for _, m := range members {
		m.GuildID = g.ID
		_ = s.upsertMember(ctx, m)
	}
	var incomingVoiceStates map[snowflake.ID]struct{}
	if reconcile {
		incomingVoiceStates = make(map[snowflake.ID]struct{}, len(voiceStates))
	}
	for _, vs := range voiceStates {
		vs.GuildID = option.Some(g.ID)
		if chID, ok := vs.ChannelID.Get(); ok && chID != 0 {
			if reconcile {
				incomingVoiceStates[vs.UserID] = struct{}{}
			}
			_ = s.VoiceStates.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: vs.UserID}, vs)
		}
	}
	if reconcile {
		reconcileScoped(
			ctx, s.VoiceStates, g.ID, incomingVoiceStates,
			func(vs types.VoiceStateData) snowflake.ID { return vs.UserID },
			func(vs types.VoiceStateData) CompositeKey { return CompositeKey{ScopeID: g.ID, EntityID: vs.UserID} },
			func(k CompositeKey, _ types.VoiceStateData) bool { return k.ScopeID == g.ID },
		)
	}
	for _, p := range presences {
		p.GuildID = g.ID
		_ = s.Presences.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: p.User.ID}, p)
	}
	var incomingStages map[snowflake.ID]struct{}
	if reconcile {
		incomingStages = make(map[snowflake.ID]struct{}, len(stageInstances))
	}
	for _, st := range stageInstances {
		st.GuildID = g.ID
		if reconcile {
			incomingStages[st.ChannelID] = struct{}{}
		}
		_ = s.StageInstances.Set(ctx, st.ChannelID, st)
	}
	if reconcile {
		reconcileScoped(
			ctx, s.StageInstances, g.ID, incomingStages,
			func(st types.StageInstanceData) snowflake.ID { return st.ChannelID },
			func(st types.StageInstanceData) snowflake.ID { return st.ChannelID },
			func(_ snowflake.ID, st types.StageInstanceData) bool { return st.GuildID == g.ID },
		)
	}
	var incomingEvents map[snowflake.ID]struct{}
	if reconcile {
		incomingEvents = make(map[snowflake.ID]struct{}, len(scheduledEvents))
	}
	for _, ev := range scheduledEvents {
		ev.GuildID = g.ID
		if reconcile {
			incomingEvents[ev.ID] = struct{}{}
		}
		_ = s.ScheduledEvents.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: ev.ID}, ev)
	}
	if reconcile {
		reconcileScoped(
			ctx, s.ScheduledEvents, g.ID, incomingEvents,
			func(ev types.GuildScheduledEventData) snowflake.ID { return ev.ID },
			func(ev types.GuildScheduledEventData) CompositeKey {
				return CompositeKey{ScopeID: g.ID, EntityID: ev.ID}
			},
			func(k CompositeKey, _ types.GuildScheduledEventData) bool { return k.ScopeID == g.ID },
		)
	}
	var incomingSounds map[snowflake.ID]struct{}
	if reconcile {
		incomingSounds = make(map[snowflake.ID]struct{}, len(soundboardSounds))
	}
	for _, sb := range soundboardSounds {
		sb.GuildID = option.Some(g.ID)
		if reconcile {
			incomingSounds[sb.SoundID] = struct{}{}
		}
		_ = s.SoundboardSounds.Set(ctx, CompositeKey{ScopeID: g.ID, EntityID: sb.SoundID}, sb)
	}
	if reconcile {
		reconcileScoped(
			ctx, s.SoundboardSounds, g.ID, incomingSounds,
			func(sb types.SoundboardSoundData) snowflake.ID { return sb.SoundID },
			func(sb types.SoundboardSoundData) CompositeKey {
				return CompositeKey{ScopeID: g.ID, EntityID: sb.SoundID}
			},
			func(k CompositeKey, _ types.SoundboardSoundData) bool { return k.ScopeID == g.ID },
		)
	}
	return nil
}

func isNoopStore[K comparable, V any](st Store[K, V]) bool {
	switch st.(type) {
	case NoopStore[K, V], *NoopStore[K, V]:
		return true
	default:
		return false
	}
}

func reconcileScoped[K comparable, V any](
	ctx context.Context,
	st Store[K, V],
	guildID snowflake.ID,
	incoming map[snowflake.ID]struct{},
	idOf func(V) snowflake.ID,
	keyOf func(V) K,
	match func(K, V) bool,
) {
	var cached []V
	if idx, ok := st.(ScopedStore[K, V]); ok {
		var err error
		cached, err = idx.GetByScope(ctx, guildID)
		if err != nil {
			return
		}
	} else {
		if err := st.Range(ctx, func(k K, v V) bool {
			if match(k, v) {
				cached = append(cached, v)
			}
			return true
		}); err != nil {
			return
		}
	}
	for _, v := range cached {
		if _, keep := incoming[idOf(v)]; !keep {
			_ = st.Delete(ctx, keyOf(v))
		}
	}
}

func (s *StateCache) upsertMember(ctx context.Context, m types.MemberData) error {
	if m.User == nil {
		return nil
	}
	_ = s.Users.Set(ctx, m.User.ID, *m.User)
	return s.Members.Set(ctx, CompositeKey{ScopeID: m.GuildID, EntityID: m.User.ID}, m)
}

type partialMessageUpdate struct {
	ID              snowflake.ID                            `json:"id"`
	ChannelID       snowflake.ID                            `json:"channel_id"`
	GuildID         option.Optional[snowflake.ID]           `json:"guild_id,omitzero"`
	Author          *types.UserData                         `json:"author,omitzero"`
	Content         option.Optional[string]                 `json:"content,omitzero"`
	Timestamp       option.Optional[time.Time]              `json:"timestamp,omitzero"`
	EditedTimestamp option.Nullable[time.Time]              `json:"edited_timestamp,omitzero"`
	TTS             option.Optional[bool]                   `json:"tts,omitzero"`
	MentionEveryone option.Optional[bool]                   `json:"mention_everyone,omitzero"`
	Mentions        option.Optional[[]types.UserData]       `json:"mentions,omitzero"`
	MentionRoles    option.Optional[[]snowflake.ID]         `json:"mention_roles,omitzero"`
	Attachments     option.Optional[[]types.AttachmentData] `json:"attachments,omitzero"`
	Embeds          option.Optional[[]types.EmbedData]      `json:"embeds,omitzero"`
	Pinned          option.Optional[bool]                   `json:"pinned,omitzero"`
	Type            option.Optional[types.MessageType]      `json:"type,omitzero"`
	Flags           option.Optional[bitfield.MessageFlags]  `json:"flags,omitzero"`
	Components      option.Optional[[]types.AnyComponent]   `json:"components,omitzero"`
	Poll            *types.PollData                         `json:"poll,omitzero"`
}

func (s *StateCache) applyMessageUpdate(ctx context.Context, data jsontext.Value) error {
	var upd partialMessageUpdate
	if err := jsonv2.Unmarshal(data, &upd); err != nil {
		return fmt.Errorf("cache: decode MESSAGE_UPDATE: %w", err)
	}
	key := CompositeKey{ScopeID: upd.ChannelID, EntityID: upd.ID}
	msg, ok, err := s.Messages.Get(ctx, key)
	if err != nil {
		return err
	}
	if !ok {
		// Skip partial uncached updates (e.g. embed unfurls) so they do not evict complete cached messages.
		if upd.Author == nil || !upd.Timestamp.IsSome() {
			return nil
		}
		msg = types.MessageData{
			ID:        upd.ID,
			ChannelID: upd.ChannelID,
			GuildID:   upd.GuildID,
		}
	}

	if upd.Author != nil {
		msg.Author = upd.Author
		_ = s.Users.Set(ctx, upd.Author.ID, *upd.Author)
	}
	if upd.GuildID.IsSome() {
		msg.GuildID = upd.GuildID
	}
	if v, ok := upd.Content.Unwrap(); ok {
		msg.Content = v
	}
	if v, ok := upd.Timestamp.Unwrap(); ok {
		msg.Timestamp = v
	}
	if !upd.EditedTimestamp.IsUndefined() {
		msg.EditedTimestamp = upd.EditedTimestamp
	}
	if v, ok := upd.TTS.Unwrap(); ok {
		msg.TTS = v
	}
	if v, ok := upd.MentionEveryone.Unwrap(); ok {
		msg.MentionEveryone = v
	}
	if v, ok := upd.Mentions.Unwrap(); ok {
		msg.Mentions = v
	}
	if v, ok := upd.MentionRoles.Unwrap(); ok {
		msg.MentionRoles = v
	}
	if v, ok := upd.Attachments.Unwrap(); ok {
		msg.Attachments = v
	}
	if v, ok := upd.Embeds.Unwrap(); ok {
		msg.Embeds = v
	}
	if v, ok := upd.Pinned.Unwrap(); ok {
		msg.Pinned = v
	}
	if v, ok := upd.Type.Unwrap(); ok {
		msg.Type = v
	}
	if upd.Flags.IsSome() {
		msg.Flags = upd.Flags
	}
	if v, ok := upd.Components.Unwrap(); ok {
		msg.Components = v
	}
	if upd.Poll != nil {
		msg.Poll = upd.Poll
	}

	return s.Messages.Set(ctx, key, msg)
}
