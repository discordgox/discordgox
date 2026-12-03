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

type activeVoiceJoin struct {
	id     uint64
	cancel context.CancelFunc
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
	if !ok || ep == "" {
		if err := vc.Suspend(); err != nil && vc.Status() != voice.StatusClosed && c.Logger != nil {
			c.Logger.Warn("voice server suspend failed", "guild_id", ev.GuildID, "err", err)
		}
		return
	}
	if ev.Token == "" {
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
	var (
		waitCtx context.Context
		cancel  context.CancelFunc
	)
	if cfg.Timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, cfg.Timeout)
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		waitCtx, cancel = context.WithTimeout(ctx, 15*time.Second)
	} else {
		waitCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	c.voiceMu.Lock()
	if c.voiceClosing {
		c.voiceMu.Unlock()
		return nil, errors.New("discord: client is closing")
	}
	if prevJoin := c.voiceJoins[guildID]; prevJoin != nil && prevJoin.cancel != nil {
		prevJoin.cancel()
	}
	c.nextVoiceJoinID++
	joinID := c.nextVoiceJoinID
	if c.voiceJoins == nil {
		c.voiceJoins = make(map[Snowflake]*activeVoiceJoin)
	}
	c.voiceJoins[guildID] = &activeVoiceJoin{id: joinID, cancel: cancel}

	existingVC := c.voiceConns[guildID]
	canMoveExisting := existingVC != nil && existingVC.Status() != voice.StatusClosed && cfg.DAVEEngine == nil
	if !canMoveExisting {
		c.voiceJoining[guildID]++
	}
	c.voiceMu.Unlock()

	joiningHeld := !canMoveExisting
	cleanupJoinState := func() {
		c.voiceMu.Lock()
		if cur := c.voiceJoins[guildID]; cur != nil && cur.id == joinID {
			delete(c.voiceJoins, guildID)
		}
		if joiningHeld {
			if n := c.voiceJoining[guildID]; n <= 1 {
				delete(c.voiceJoining, guildID)
			} else {
				c.voiceJoining[guildID] = n - 1
			}
			joiningHeld = false
		}
		c.voiceMu.Unlock()
	}
	defer cleanupJoinState()

	if canMoveExisting {
		movedCh := make(chan string, 1)
		unsubMove := On(c, func(ev *VoiceStateUpdateEvent) {
			if ev == nil || ev.After.GuildID.ValueOr(0) != guildID || ev.After.UserID != selfID {
				return
			}
			ch, hasCh := ev.After.ChannelID.Get()
			if !hasCh || ch != channelID || ev.After.SessionID == "" {
				return
			}
			select {
			case movedCh <- ev.After.SessionID:
			default:
			}
		})
		defer unsubMove()

		if err := c.Gateway.SendToGuild(waitCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
			GuildID:   guildID,
			ChannelID: option.Value(channelID),
			SelfMute:  cfg.SelfMute,
			SelfDeaf:  cfg.SelfDeaf,
		}); err != nil {
			return nil, err
		}

		select {
		case sessID := <-movedCh:
			unsubMove()
			if waitCtx.Err() != nil {
				return nil, waitCtx.Err()
			}
			c.voiceMu.Lock()
			curJoin := c.voiceJoins[guildID]
			stillValid := !c.voiceClosing && c.voiceConns[guildID] == existingVC && curJoin != nil && curJoin.id == joinID
			if curJoin != nil && curJoin.id == joinID {
				delete(c.voiceJoins, guildID)
			}
			c.voiceMu.Unlock()
			if !stillValid {
				return nil, errors.New("discord: voice join superseded or canceled")
			}
			if err := existingVC.UpdateSession(channelID, sessID); err != nil {
				return nil, err
			}
			return existingVC, nil
		case <-waitCtx.Done():
			return nil, waitCtx.Err()
		}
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

	unsubState := On(c, func(ev *VoiceStateUpdateEvent) {
		if ev == nil || ev.After.GuildID.ValueOr(0) != guildID || ev.After.UserID != selfID {
			return
		}
		ch, hasCh := ev.After.ChannelID.Get()
		if !hasCh || ch != channelID || ev.After.SessionID == "" {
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
		c.voiceMu.Lock()
		curJoin := c.voiceJoins[guildID]
		shouldSendNull := !c.voiceClosing && curJoin != nil && curJoin.id == joinID
		c.voiceMu.Unlock()
		if shouldSendNull {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			_ = c.Gateway.SendToGuild(cleanupCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
				GuildID:   guildID,
				ChannelID: option.Null[Snowflake](),
			})
		}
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

	unsubState()
	unsubServer()

	// Register vc and clear voiceJoining BEFORE vc.Connect so mid-handshake
	// VOICE_STATE_UPDATE, VOICE_SERVER_UPDATE, LeaveVoice, and Close act on vc.
	c.voiceMu.Lock()
	curJoin := c.voiceJoins[guildID]
	superseded := c.voiceClosing || curJoin == nil || curJoin.id != joinID || waitCtx.Err() != nil
	if curJoin != nil && curJoin.id == joinID {
		delete(c.voiceJoins, guildID)
	}
	if joiningHeld {
		if n := c.voiceJoining[guildID]; n <= 1 {
			delete(c.voiceJoining, guildID)
		} else {
			c.voiceJoining[guildID] = n - 1
		}
		joiningHeld = false
	}
	if superseded {
		c.voiceMu.Unlock()
		_ = vc.Close(context.Background())
		if waitCtx.Err() != nil {
			return nil, waitCtx.Err()
		}
		return nil, errors.New("discord: voice join superseded or canceled")
	}
	prev := c.voiceConns[guildID]
	c.voiceConns[guildID] = vc
	c.voiceMu.Unlock()

	if prev != nil {
		_ = prev.Close(context.Background())
	}

	if err := vc.Connect(waitCtx); err != nil {
		_ = vc.Close(context.Background())
		c.voiceMu.Lock()
		stillOwned := c.voiceConns[guildID] == vc
		isClosing := c.voiceClosing
		if stillOwned {
			delete(c.voiceConns, guildID)
		}
		c.voiceMu.Unlock()
		if stillOwned && !isClosing {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			_ = c.Gateway.SendToGuild(cleanupCtx, guildID, types.GatewayOpVoiceStateUpdate, voiceStateUpdatePayload{
				GuildID:   guildID,
				ChannelID: option.Null[Snowflake](),
			})
		}
		return nil, err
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
	if activeJoin := c.voiceJoins[guildID]; activeJoin != nil && activeJoin.cancel != nil {
		activeJoin.cancel()
		delete(c.voiceJoins, guildID)
	}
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
	c.voiceClosing = true
	for gid, activeJoin := range c.voiceJoins {
		if activeJoin != nil && activeJoin.cancel != nil {
			activeJoin.cancel()
		}
		delete(c.voiceJoins, gid)
	}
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
