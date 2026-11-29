package discord

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/types"
)

// MemberChunkRequest configures a Gateway Opcode 8 guild member chunking request.
// When UserIDs is empty, Query defaults to "" (serializing `"query":""`) to request all members.
type MemberChunkRequest struct {
	Query     string
	Limit     int
	Presences bool
	UserIDs   []Snowflake
	Nonce     string
}

// MemberChunkResult holds the reassembled members, not-found IDs, and optional presences
// collected across all GUILD_MEMBERS_CHUNK dispatch frames for one Op 8 request.
type MemberChunkResult struct {
	GuildID        Snowflake
	Members        []*Member
	NotFound       []Snowflake
	Presences      []types.PresenceUpdateData
	ChunksReceived int
}

type memberChunkWaiter struct {
	mu         sync.Mutex
	guildID    Snowflake
	seenChunks map[int]bool
	members    []types.MemberData
	notFound   []Snowflake
	presences  []types.PresenceUpdateData
	done       chan struct{}
	closed     bool
}

func (w *memberChunkWaiter) addChunk(chunk types.GuildMembersChunkData) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if w.seenChunks[chunk.ChunkIndex] {
		return
	}
	w.seenChunks[chunk.ChunkIndex] = true

	for _, m := range chunk.Members {
		m.GuildID = chunk.GuildID
		w.members = append(w.members, m)
	}
	if len(chunk.NotFound) > 0 {
		w.notFound = append(w.notFound, chunk.NotFound...)
	}
	if len(chunk.Presences) > 0 {
		for _, p := range chunk.Presences {
			p.GuildID = chunk.GuildID
			w.presences = append(w.presences, p)
		}
	}

	total := max(1, chunk.ChunkCount)
	if len(w.seenChunks) >= total {
		w.closed = true
		close(w.done)
	}
}

// RequestGuildMembers sends Gateway Opcode 8 (Request Guild Members) for guildID and blocks
// until all matching GUILD_MEMBERS_CHUNK frames arrive or ctx cancels.
func (c *Client) RequestGuildMembers(ctx context.Context, guildID Snowflake, req MemberChunkRequest) (*MemberChunkResult, error) {
	if c == nil || c.Gateway == nil {
		return nil, errors.New("discord: gateway manager is not initialized")
	}
	nonce := req.Nonce
	if nonce == "" {
		nonce = fmt.Sprintf("c%d", c.nextChunkNonce.Add(1))
	}

	waiter := &memberChunkWaiter{
		guildID:    guildID,
		seenChunks: make(map[int]bool),
		done:       make(chan struct{}),
	}

	c.chunkMu.Lock()
	if c.chunkWaiters == nil {
		c.chunkWaiters = make(map[string]*memberChunkWaiter)
	}
	if _, exists := c.chunkWaiters[nonce]; exists {
		c.chunkMu.Unlock()
		return nil, fmt.Errorf("discord: duplicate member chunk nonce %q", nonce)
	}
	c.chunkWaiters[nonce] = waiter
	c.chunkMu.Unlock()

	defer func() {
		c.chunkMu.Lock()
		delete(c.chunkWaiters, nonce)
		c.chunkMu.Unlock()
	}()

	payload := types.RequestGuildMembersData{
		GuildID: guildID,
		Limit:   req.Limit,
		Nonce:   option.Some(nonce),
	}
	if req.Presences {
		payload.Presences = option.Some(true)
	}
	if len(req.UserIDs) > 0 {
		payload.UserIDs = append([]Snowflake(nil), req.UserIDs...)
	} else {
		payload.Query = option.Some(req.Query)
	}

	if err := c.Gateway.RequestGuildMembers(ctx, payload); err != nil {
		return nil, err
	}

	select {
	case <-waiter.done:
		waiter.mu.Lock()
		res := &MemberChunkResult{
			GuildID:        guildID,
			Members:        make([]*Member, len(waiter.members)),
			NotFound:       append([]Snowflake(nil), waiter.notFound...),
			Presences:      append([]types.PresenceUpdateData(nil), waiter.presences...),
			ChunksReceived: len(waiter.seenChunks),
		}
		for i, md := range waiter.members {
			res.Members[i] = c.wrapMember(md, false)
		}
		waiter.mu.Unlock()
		return res, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Client) handleMemberChunkForWaiters(chunk types.GuildMembersChunkData) {
	nonce, ok := chunk.Nonce.Unwrap()
	if !ok || nonce == "" {
		return
	}
	c.chunkMu.Lock()
	waiter := c.chunkWaiters[nonce]
	c.chunkMu.Unlock()
	if waiter != nil {
		waiter.addChunk(chunk)
	}
}
