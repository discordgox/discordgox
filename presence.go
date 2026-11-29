package discord

import (
	"context"
	"errors"

	"github.com/discordgox/discord.go/option"
	"github.com/discordgox/discord.go/types"
)

// WithPresence sets the initial Gateway presence payload sent in IDENTIFY (Op 2).
func WithPresence(p types.GatewayPresenceUpdateData) ClientOption {
	return func(o *clientOptions) error {
		cp := normalizePresence(p)
		o.initialPresence = &cp
		return nil
	}
}

func normalizePresence(p types.GatewayPresenceUpdateData) types.GatewayPresenceUpdateData {
	if p.Since.IsUndefined() {
		p.Since = option.Null[int64]()
	}
	if p.Activities == nil {
		p.Activities = []types.ActivityData{}
	} else {
		p.Activities = append([]types.ActivityData(nil), p.Activities...)
	}
	if p.Status == "" {
		p.Status = types.PresenceStatusOnline
	}
	return p
}

// SetPresence sends a Gateway Opcode 3 Presence Update across all managed shards.
func (c *Client) SetPresence(ctx context.Context, p types.GatewayPresenceUpdateData) error {
	if c == nil || c.Gateway == nil {
		return errors.New("discord: gateway manager is not initialized")
	}
	return c.Gateway.UpdatePresence(ctx, normalizePresence(p))
}

// SetShardPresence sends a Gateway Opcode 3 Presence Update on a single shard.
func (c *Client) SetShardPresence(ctx context.Context, shardID int, p types.GatewayPresenceUpdateData) error {
	if c == nil || c.Gateway == nil {
		return errors.New("discord: gateway manager is not initialized")
	}
	return c.Gateway.UpdateShardPresence(ctx, shardID, normalizePresence(p))
}

// SetActivity is a convenience wrapper around SetPresence updating the bot's online status
// and activity list across all shards.
func (c *Client) SetActivity(ctx context.Context, status types.PresenceStatus, activities ...types.ActivityData) error {
	if activities == nil {
		activities = []types.ActivityData{}
	}
	return c.SetPresence(ctx, types.GatewayPresenceUpdateData{
		Since:      option.Null[int64](),
		Status:     status,
		Activities: activities,
	})
}
