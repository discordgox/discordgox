package discord

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/types"
	"github.com/discordgox/discordgox/voice"
)

// JoinVoiceOptions configures joining a guild voice or stage channel.
type JoinVoiceOptions struct {
	SelfMute   bool
	SelfDeaf   bool
	DAVEEngine voice.DAVEEngine
	Timeout    time.Duration
}

type voiceStateUpdatePayload struct {
	GuildID   Snowflake                  `json:"guild_id"`
	ChannelID option.Nullable[Snowflake] `json:"channel_id"`
	SelfMute  bool                       `json:"self_mute"`
	SelfDeaf  bool                       `json:"self_deaf"`
}

func (c *Client) ensureVoiceHandlers() {
	if c == nil {
		return
	}
	c.voiceHandlersOnce.Do(func() {
		On(c, c.handleVoiceStateUpdate)
		On(c, c.handleVoiceServerUpdate)
	})
}

func (c *Client) handleVoiceStateUpdate(ev *VoiceStateUpdateEvent) {
	if c == nil || c.State == nil || ev == nil {
		return
	}
	selfID := Snowflake(c.State.SelfUserID.Load())
	guildID := ev.After.GuildID.ValueOr(0)
	if selfID == 0 || guildID == 0 || ev.After.UserID != selfID {
		return
	}

	chID, hasChan := ev.After.ChannelID.Get()
	c.voiceMu.Lock()
	if c.voiceJoining[guildID] > 0 {
		c.voiceMu.Unlock()
		return
	}
	vc := c.voiceConns[guildID]
	if vc == nil {
		c.voiceMu.Unlock()
		return
	}
	if !hasChan || chID == 0 {
		delete(c.voiceConns, guildID)
		c.voiceMu.Unlock()
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = vc.Close(closeCtx)
		return
	}
	c.voiceMu.Unlock()

	if ev.After.SessionID == "" {
		return
	}
	if err := vc.UpdateSession(chID, ev.After.SessionID); err != nil && vc.Status() != voice.StatusClosed && c.Logger != nil {
		c.Logger.Warn("voice session update failed", "guild_id", guildID, "channel_id", chID, "err", err)
	}
}

func (c *Client) handleVoiceServerUpdate(ev *VoiceServerUpdateEvent) {
	if c == nil || ev == nil || ev.GuildID == 0 {
		return
	}

	c.voiceMu.Lock()
	if c.voiceJoining[ev.GuildID] > 0 {
		c.voiceMu.Unlock()
		return
	}
	vc := c.voiceConns[ev.GuildID]
	c.voiceMu.Unlock()
	if vc == nil {
		return
	}

	ep, ok := ev.Endpoint.Get()
	if !ok || ep == "" || ev.Token == "" {
		return
	}
	if err := vc.UpdateServer(ep, ev.Token); err != nil && vc.Status() != voice.StatusClosed && c.Logger != nil {
		c.Logger.Warn("voice server migration failed", "guild_id", ev.GuildID, "err", err)
	}
}

// JoinVoice sends Gateway Opcode 4 VOICE_STATE_UPDATE, waits for both
// VOICE_STATE_UPDATE (session_id) and VOICE_SERVER_UPDATE (token, endpoint),
// and establishes a Voice v8 encrypted UDP connection to channelID.
func (c *Client) JoinVoice(ctx context.Context, guildID, channelID Snowflake, opts ...JoinVoiceOptions) (*voice.Connection, error) {
	if c == nil || c.Gateway == nil || c.State == nil {
		return nil, errors.New("discord: client is not initialized")
	}
	selfID := Snowflake(c.State.SelfUserID.Load())
	if guildID == 0 || channelID == 0 {
		return nil, errors.New("discord: guildID and channelID are required")
	}
	if selfID == 0 {
		return nil, errors.New("discord: self user ID unavailable (client not READY)")
	}

	c.ensureVoiceHandlers()

	var cfg JoinVoiceOptions
	if len(opts) > 0 {
		cfg = opts[0]
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if cfg.Timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		waitCtx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}

	var (
		mu        sync.Mutex
		sessionID string
		token     string
		endpoint  string
		readyOnce sync.Once
		bothReady = make(chan struct{})
	)

	checkBoth := func() {
		if sessionID != "" && token != "" && endpoint != "" {
			readyOnce.Do(func() { close(bothReady) })
		}
	}

	c.voiceMu.Lock()
	c.voiceJoining[guildID]++
	c.voiceMu.Unlock()
	joined := false
	defer func() {
		if !joined {
			c.voiceMu.Lock()
			if n := c.voiceJoining[guildID]; n <= 1 {
				delete(c.voiceJoining, guildID)
			} else {
				c.voiceJoining[guildID] = n - 1
			}
			c.voiceMu.Unlock()
		}
	}()

	unsubState := On(c, func(ev *VoiceStateUpdateEvent) {
		if ev == nil || ev.After.GuildID.ValueOr(0) != guildID || ev.After.UserID != selfID {
			return
		}
		if ev.After.SessionID == "" {
			return
		}
		mu.Lock()
		sessionID = ev.After.SessionID
		checkBoth()
		mu.Unlock()
	})
	defer unsubState()

	unsubServer := On(c, func(ev *VoiceServerUpdateEvent) {
		if ev == nil || ev.GuildID != guildID {
			return
		}
		ep, ok := ev.Endpoint.Get()
		if !ok || ep == "" || ev.Token == "" {
			return
		}
		mu.Lock()
		token = ev.Token
		endpoint = ep
		checkBoth()
		mu.Unlock()
	})
	defer unsubServer()

	if err := c.Gateway.SendToGuild(waitCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
		GuildID:   guildID,
		ChannelID: option.Value(channelID),
		SelfMute:  cfg.SelfMute,
		SelfDeaf:  cfg.SelfDeaf,
	}); err != nil {
		return nil, err
	}

	select {
	case <-bothReady:
	case <-waitCtx.Done():
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = c.Gateway.SendToGuild(cleanupCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
			GuildID:   guildID,
			ChannelID: option.Null[Snowflake](),
		})
		return nil, waitCtx.Err()
	}

	mu.Lock()
	sessID, tok, ep := sessionID, token, endpoint
	mu.Unlock()

	vc := voice.NewConnection(voice.Config{
		GuildID:    guildID,
		ChannelID:  channelID,
		UserID:     selfID,
		SessionID:  sessID,
		Endpoint:   ep,
		Token:      tok,
		DAVEEngine: cfg.DAVEEngine,
		Logger:     c.Logger,
	})
	if err := vc.Connect(waitCtx); err != nil {
		_ = vc.Close(context.Background())
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_ = c.Gateway.SendToGuild(cleanupCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
			GuildID:   guildID,
			ChannelID: option.Null[Snowflake](),
		})
		return nil, err
	}

	unsubState()
	unsubServer()

	c.voiceMu.Lock()
	if n := c.voiceJoining[guildID]; n <= 1 {
		delete(c.voiceJoining, guildID)
	} else {
		c.voiceJoining[guildID] = n - 1
	}
	prev := c.voiceConns[guildID]
	c.voiceConns[guildID] = vc
	c.voiceMu.Unlock()
	joined = true

	if prev != nil {
		_ = prev.Close(context.Background())
	}

	return vc, nil
}

// VoiceConnection returns the active voice.Connection for guildID if present.
func (c *Client) VoiceConnection(guildID Snowflake) (*voice.Connection, bool) {
	if c == nil {
		return nil, false
	}
	c.voiceMu.Lock()
	defer c.voiceMu.Unlock()
	vc, ok := c.voiceConns[guildID]
	return vc, ok
}

// LeaveVoice disconnects from any voice channel in guildID and informs Discord via Op 4.
func (c *Client) LeaveVoice(ctx context.Context, guildID Snowflake) error {
	if c == nil {
		return nil
	}
	c.voiceMu.Lock()
	vc := c.voiceConns[guildID]
	delete(c.voiceConns, guildID)
	c.voiceMu.Unlock()

	if vc != nil {
		_ = vc.Close(ctx)
	}
	if c.Gateway != nil {
		_ = c.Gateway.SendToGuild(ctx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
			GuildID:   guildID,
			ChannelID: option.Null[Snowflake](),
		})
	}
	return nil
}

func (c *Client) closeAllVoice(ctx context.Context) {
	c.voiceMu.Lock()
	conns := make([]*voice.Connection, 0, len(c.voiceConns))
	for gid, vc := range c.voiceConns {
		if vc != nil {
			conns = append(conns, vc)
		}
		delete(c.voiceConns, gid)
	}
	c.voiceMu.Unlock()

	for _, vc := range conns {
		_ = vc.Close(ctx)
	}
}
