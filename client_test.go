package discord_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/metrics"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/klauspost/compress/zstd"
)

type recordedREST struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

type mockGatewayREST struct {
	srv *httptest.Server

	mu         sync.Mutex
	requests   []recordedREST
	sendQueues []chan any
	identified chan struct{}

	// Optional REST override hook for specific paths.
	onREST func(w http.ResponseWriter, r *http.Request, body []byte) bool

	// Optional Gateway incoming frame hook (runs on WebSocket reader goroutine).
	onGatewayFrame func(op types.GatewayOpcode, raw []byte, sendCh chan<- any)
}

func newMockGatewayREST(t *testing.T) *mockGatewayREST {
	t.Helper()
	m := &mockGatewayREST{
		identified: make(chan struct{}),
	}
	var identifyOnce sync.Once

	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/gateway":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()

			if got := r.URL.Query().Get("compress"); got != "zstd-stream" {
				t.Errorf("gateway compress query = %q, want zstd-stream", got)
			}

			var buf bytes.Buffer
			zenc, err := zstd.NewWriter(&buf)
			if err != nil {
				t.Error(err)
				return
			}
			defer zenc.Close()

			sendCh := make(chan any, 64)
			m.mu.Lock()
			m.sendQueues = append(m.sendQueues, sendCh)
			m.mu.Unlock()

			// Enqueue initial Op 10 Hello.
			sendCh <- map[string]any{
				"op": 10,
				"d":  map[string]any{"heartbeat_interval": 2500},
			}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()

			// Reader goroutine handles client Heartbeat and Identify frames.
			go func() {
				defer cancel()
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						return
					}
					var frame struct {
						Op types.GatewayOpcode `json:"op"`
					}
					_ = jsonv2.Unmarshal(raw, &frame)
					m.mu.Lock()
					gwHook := m.onGatewayFrame
					m.mu.Unlock()
					if gwHook != nil {
						gwHook(frame.Op, raw, sendCh)
					}
					switch frame.Op {
					case types.GatewayOpHeartbeat:
						select {
						case sendCh <- map[string]any{"op": 11}:
						case <-ctx.Done():
							return
						}
					case types.GatewayOpIdentify:
						readyFrame := map[string]any{
							"op": 0,
							"t":  "READY",
							"s":  1,
							"d": map[string]any{
								"v": 10,
								"user": map[string]any{
									"id":            "1001",
									"username":      "discordgo_bot",
									"discriminator": "0",
									"bot":           true,
								},
								"guilds":             []any{},
								"session_id":         "sess_test",
								"resume_gateway_url": "ws://" + r.Host + "/gateway",
								"application":        map[string]any{"id": "1001"},
							},
						}
						select {
						case sendCh <- readyFrame:
						case <-ctx.Done():
							return
						}
						identifyOnce.Do(func() { close(m.identified) })
					}
				}
			}()

			// Single writer goroutine owns zstd.Encoder and conn.Write.
			for {
				select {
				case payload := <-sendCh:
					raw, err := jsonv2.Marshal(payload)
					if err != nil {
						return
					}
					buf.Reset()
					if _, err := zenc.Write(raw); err != nil {
						return
					}
					if err := zenc.Flush(); err != nil {
						return
					}
					if err := conn.Write(ctx, websocket.MessageBinary, append([]byte(nil), buf.Bytes()...)); err != nil {
						return
					}
				case <-ctx.Done():
					return
				}
			}

		case r.URL.Path == "/api/v10/gateway/bot":
			w.Header().Set("Content-Type", "application/json")
			wsURL := "ws" + strings.TrimPrefix(m.srv.URL, "http") + "/gateway"
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"url":    wsURL,
				"shards": 1,
				"session_start_limit": map[string]any{
					"total":           1000,
					"remaining":       999,
					"reset_after":     10000,
					"max_concurrency": 1,
				},
			})

		default:
			body, _ := io.ReadAll(r.Body)
			m.mu.Lock()
			m.requests = append(m.requests, recordedREST{
				Method: r.Method,
				Path:   r.URL.Path,
				Query:  r.URL.RawQuery,
				Body:   body,
			})
			hook := m.onREST
			m.mu.Unlock()

			if hook != nil && hook(w, r, body) {
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockGatewayREST) broadcastDispatch(seq int, eventType string, data any) {
	frame := map[string]any{
		"op": 0,
		"t":  eventType,
		"s":  seq,
		"d":  data,
	}
	m.mu.Lock()
	queues := append([]chan any(nil), m.sendQueues...)
	m.mu.Unlock()
	for _, q := range queues {
		q <- frame
	}
}

func (m *mockGatewayREST) restRequests() []recordedREST {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]recordedREST, len(m.requests))
	copy(out, m.requests)
	return out
}

func TestClientEndToEndReplyAndAwaitComponent(t *testing.T) {
	t.Parallel()

	srv := newMockGatewayREST(t)
	const channelID snowflake.ID = 3001
	const triggerMsgID snowflake.ID = 4001
	const replyMsgID snowflake.ID = 5001
	const clickInterID snowflake.ID = 6001

	var createdReply atomic.Bool
	srv.onREST = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/channels/3001/messages":
			createdReply.Store(true)
			w.Header().Set("Content-Type", "application/json")
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"id":         replyMsgID.String(),
				"channel_id": channelID.String(),
				"content":    "Confirm action?",
				"timestamp":  time.Now().UTC().Format(time.RFC3339),
				"author": map[string]any{
					"id":            "1001",
					"username":      "discordgo_bot",
					"discriminator": "0",
					"bot":           true,
				},
			})
			return true

		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/interactions/6001/tok_btn/callback":
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot fake-token",
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildMessages|bitfield.IntentMessageContent),
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("discord.New error = %v", err)
	}

	readyCh := make(chan *discord.ReadyEvent, 1)
	client.OnReady(func(e *discord.ReadyEvent) {
		select {
		case readyCh <- e:
		default:
		}
	})

	flowDone := make(chan error, 1)
	client.OnMessageCreate(func(e *discord.MessageCreateEvent) {
		if e.Content() != "!panel" {
			return
		}
		msgBuilder := builders.NewMessage().
			SetContent("Confirm action?").
			AddActionRow(builders.NewActionRow().AddComponents(
				builders.NewSuccessButton("confirm_btn", "Confirm"),
			))

		sent, err := e.ReplyBuilder(ctx, msgBuilder)
		if err != nil {
			flowDone <- err
			return
		}

		// Trigger a component click after the reply message was sent and cached.
		srv.broadcastDispatch(3, "INTERACTION_CREATE", map[string]any{
			"id":             clickInterID.String(),
			"application_id": "1001",
			"type":           3, // MessageComponent
			"channel_id":     channelID.String(),
			"token":          "tok_btn",
			"version":        1,
			"user": map[string]any{
				"id":            "2002",
				"username":      "alice",
				"discriminator": "0",
			},
			"message": map[string]any{
				"id":         sent.ID().String(),
				"channel_id": channelID.String(),
				"content":    "Confirm action?",
				"timestamp":  time.Now().UTC().Format(time.RFC3339),
			},
			"data": map[string]any{
				"custom_id":      "confirm_btn",
				"component_type": 2,
			},
		})

		btn, err := sent.AwaitComponent(ctx, collectors.Options[*discord.Interaction]{
			Timeout: 2 * time.Second,
			Filter: func(i *discord.Interaction) bool {
				return i.CustomID() == "confirm_btn"
			},
		})
		if err != nil {
			flowDone <- err
			return
		}

		if _, err := btn.Update(ctx, discord.ReplyOptions{
			Content: option.Some("Confirmed!"),
		}); err != nil {
			flowDone <- err
			return
		}

		if !btn.IsAcknowledged() {
			flowDone <- errors.New("expected btn.IsAcknowledged() == true")
			return
		}
		// Double-reply must fail locally with ErrInteractionAlreadyAcknowledged.
		if _, err := btn.ReplyContent(ctx, "dup", false); !errors.Is(err, discord.ErrInteractionAlreadyAcknowledged) {
			flowDone <- err
			return
		}
		flowDone <- nil
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("client.Connect error = %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	select {
	case ready := <-readyCh:
		if ready.User == nil || ready.User.Username() != "discordgo_bot" {
			t.Fatalf("unexpected ready user: %+v", ready.User)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for READY")
	}

	self, ok := client.SelfUser()
	if !ok || self.ID() != 1001 || self.Username() != "discordgo_bot" {
		t.Fatalf("SelfUser = (%+v, %v), want id=1001", self, ok)
	}

	srv.broadcastDispatch(2, "MESSAGE_CREATE", map[string]any{
		"id":         triggerMsgID.String(),
		"channel_id": channelID.String(),
		"content":    "!panel",
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"author": map[string]any{
			"id":            "2002",
			"username":      "alice",
			"discriminator": "0",
		},
	})

	select {
	case err := <-flowDone:
		if err != nil {
			t.Fatalf("interactive flow failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for reply + await component flow")
	}

	if !createdReply.Load() {
		t.Fatal("expected POST /channels/3001/messages to be called")
	}
	// Verify reply message was cached automatically by MessageManager.Send.
	if cached, ok := client.Messages.Cache(channelID, replyMsgID); !ok || cached.Content() != "Confirm action?" {
		t.Fatalf("cached reply = (%+v, %v)", cached, ok)
	}

	// Verify interaction callback sent type=7 (UpdateMessage).
	reqs := srv.restRequests()
	var sawCallback bool
	for _, r := range reqs {
		if r.Path == "/api/v10/interactions/6001/tok_btn/callback" {
			sawCallback = true
			var cb types.InteractionCallbackResponse
			if err := jsonv2.Unmarshal(r.Body, &cb); err != nil {
				t.Fatalf("decode callback: %v", err)
			}
			if cb.Type != types.InteractionCallbackUpdateMessage {
				t.Fatalf("callback type = %d, want 7 (UpdateMessage)", cb.Type)
			}
			if cb.Data == nil || cb.Data.Content.ValueOr("") != "Confirmed!" {
				t.Fatalf("callback data = %+v, want Confirmed!", cb.Data)
			}
		}
	}
	if !sawCallback {
		t.Fatal("missing interaction callback HTTP request")
	}
}

func TestClientManagersPartialsAndBeforeUpdate(t *testing.T) {
	t.Parallel()

	t.Run("managers permissions before_update and default partials", func(t *testing.T) {
		t.Parallel()
		srv := newMockGatewayREST(t)

		const guildID snowflake.ID = 7001
		const channelID snowflake.ID = 7002
		const roleModID snowflake.ID = 7003
		const userID snowflake.ID = 7004
		const fetchedGuildID snowflake.ID = 7099
		const fetchedMsgID snowflake.ID = 7100

		srv.onREST = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v10/guilds/7099":
				_ = jsonv2.MarshalWrite(w, map[string]any{
					"id":       fetchedGuildID.String(),
					"name":     "Fetched Guild",
					"owner_id": "7004",
					"roles":    []any{},
					"emojis":   []any{},
				})
				return true
			case r.Method == http.MethodGet && r.URL.Path == "/api/v10/channels/7002/messages/7100":
				_ = jsonv2.MarshalWrite(w, map[string]any{
					"id":         fetchedMsgID.String(),
					"channel_id": channelID.String(),
					"content":    "from rest",
					"timestamp":  time.Now().UTC().Format(time.RFC3339),
					"author": map[string]any{
						"id":            userID.String(),
						"username":      "bob",
						"discriminator": "0",
					},
				})
				return true
			}
			return false
		}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		// PartialsNone (default) suppresses uncached MESSAGE_DELETE and uncached REACTION_ADD.
		client, err := discord.New("Bot token",
			discord.WithIntents(bitfield.IntentsNonPrivileged),
			discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
			discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		guildReady := make(chan struct{})
		client.OnGuildCreate(func(e *discord.GuildCreateEvent) {
			if e.ID() == guildID {
				close(guildReady)
			}
		})

		msgCached := make(chan struct{})
		client.OnMessageCreate(func(e *discord.MessageCreateEvent) {
			if e.ID() == 8001 {
				close(msgCached)
			}
		})

		updCh := make(chan *discord.MessageUpdateEvent, 1)
		client.OnMessageUpdate(func(e *discord.MessageUpdateEvent) {
			updCh <- e
		})

		var suppressedDeletes atomic.Int32
		client.OnMessageDelete(func(_ *discord.MessageDeleteEvent) {
			suppressedDeletes.Add(1)
		})

		var suppressedReactions atomic.Int32
		client.OnReactionAdd(func(_ *discord.ReactionAddEvent) {
			suppressedReactions.Add(1)
		})

		if err := client.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		defer func() { _ = client.Close(context.Background()) }()

		srv.broadcastDispatch(2, "GUILD_CREATE", map[string]any{
			"id":       guildID.String(),
			"name":     "Dev Server",
			"owner_id": "9999",
			"roles": []any{
				map[string]any{
					"id":          guildID.String(),
					"name":        "@everyone",
					"permissions": bitfield.PermissionViewChannel.String(),
				},
				map[string]any{
					"id":          roleModID.String(),
					"name":        "Writer",
					"permissions": "0",
				},
			},
			"emojis": []any{},
			"channels": []any{
				map[string]any{
					"id":       channelID.String(),
					"type":     0,
					"guild_id": guildID.String(),
					"name":     "general",
					"permission_overwrites": []any{
						map[string]any{
							"id":    roleModID.String(),
							"type":  0,
							"allow": bitfield.PermissionSendMessages.String(),
							"deny":  "0",
						},
					},
				},
			},
			"members": []any{
				map[string]any{
					"joined_at": time.Now().UTC().Format(time.RFC3339),
					"roles":     []string{roleModID.String()},
					"user": map[string]any{
						"id":            userID.String(),
						"username":      "bob",
						"discriminator": "0",
					},
				},
			},
		})

		select {
		case <-guildReady:
		case <-ctx.Done():
			t.Fatal("timeout waiting for GUILD_CREATE")
		}

		// Manager cache + channel PermissionsFor checks.
		ch, ok := client.Channels.Cache(channelID)
		if !ok {
			t.Fatal("expected channel in cache after GUILD_CREATE")
		}
		perms, err := ch.PermissionsFor(ctx, userID)
		if err != nil {
			t.Fatalf("PermissionsFor: %v", err)
		}
		if !perms.Has(bitfield.PermissionViewChannel | bitfield.PermissionSendMessages) {
			t.Fatalf("Permissions = %s, missing expected ViewChannel|SendMessages", perms)
		}

		// Manager Fetch populates StateCache.
		fg, err := client.Guilds.Fetch(ctx, fetchedGuildID)
		if err != nil || fg.Name() != "Fetched Guild" {
			t.Fatalf("Guilds.Fetch = (%+v, %v)", fg, err)
		}
		if _, ok := client.Guilds.Cache(fetchedGuildID); !ok {
			t.Fatal("expected fetched guild in cache")
		}
		fm, err := client.Messages.Fetch(ctx, channelID, fetchedMsgID)
		if err != nil || fm.Content() != "from rest" {
			t.Fatalf("Messages.Fetch = (%+v, %v)", fm, err)
		}

		// Before/After snapshot on MESSAGE_UPDATE.
		srv.broadcastDispatch(3, "MESSAGE_CREATE", map[string]any{
			"id":         "8001",
			"channel_id": channelID.String(),
			"guild_id":   guildID.String(),
			"content":    "before text",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
			"author": map[string]any{
				"id":            userID.String(),
				"username":      "bob",
				"discriminator": "0",
			},
		})
		<-msgCached

		srv.broadcastDispatch(4, "MESSAGE_UPDATE", map[string]any{
			"id":         "8001",
			"channel_id": channelID.String(),
			"content":    "after text",
		})

		select {
		case upd := <-updCh:
			if upd.Before == nil || upd.Before.Content() != "before text" {
				t.Fatalf("Before = %+v, want 'before text'", upd.Before)
			}
			if upd.After == nil || upd.After.Content() != "after text" || upd.After.IsPartial() {
				t.Fatalf("After = %+v, want full updated message", upd.After)
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for MESSAGE_UPDATE")
		}

		// Uncached MESSAGE_DELETE and MESSAGE_REACTION_ADD suppressed under PartialsNone.
		srv.broadcastDispatch(5, "MESSAGE_DELETE", map[string]any{
			"id":         "9999",
			"channel_id": channelID.String(),
			"guild_id":   guildID.String(),
		})
		srv.broadcastDispatch(6, "MESSAGE_REACTION_ADD", map[string]any{
			"user_id":    userID.String(),
			"channel_id": channelID.String(),
			"message_id": "9998",
			"guild_id":   guildID.String(),
			"emoji":      map[string]any{"name": "🔥"},
		})

		// Wait on a subsequent cached event barrier rather than arbitrary sleep.
		barrierDone := make(chan struct{})
		unsubBarrier := discord.On(client, func(e *discord.MessageCreateEvent) {
			if e.ID() == 8002 {
				select {
				case <-barrierDone:
				default:
					close(barrierDone)
				}
			}
		})
		defer unsubBarrier()
		srv.broadcastDispatch(7, "MESSAGE_CREATE", map[string]any{
			"id":         "8002",
			"channel_id": channelID.String(),
			"content":    "barrier",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
			"author":     map[string]any{"id": userID.String(), "username": "bob", "discriminator": "0"},
		})
		select {
		case <-barrierDone:
		case <-ctx.Done():
			t.Fatal("timeout waiting for barrier dispatch")
		}
		// Give async handlers a brief yield window before checking suppression counters.
		time.Sleep(15 * time.Millisecond)
		if suppressedDeletes.Load() != 0 {
			t.Fatalf("suppressedDeletes = %d, want 0", suppressedDeletes.Load())
		}
		if suppressedReactions.Load() != 0 {
			t.Fatalf("suppressedReactions = %d, want 0", suppressedReactions.Load())
		}
	})

	t.Run("partials enabled emits partial delete and reaction", func(t *testing.T) {
		t.Parallel()
		srv := newMockGatewayREST(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		client, err := discord.New("Bot token",
			discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
			discord.WithPartials(discord.PartialMessage|discord.PartialReaction),
			discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
		)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		delCh := make(chan *discord.MessageDeleteEvent, 1)
		reactCh := make(chan *discord.ReactionAddEvent, 1)
		client.OnMessageDelete(func(e *discord.MessageDeleteEvent) { delCh <- e })
		client.OnReactionAdd(func(e *discord.ReactionAddEvent) { reactCh <- e })

		if err := client.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		defer func() { _ = client.Close(context.Background()) }()

		srv.broadcastDispatch(2, "MESSAGE_DELETE", map[string]any{
			"id":         "9999",
			"channel_id": "7002",
			"guild_id":   "7001",
		})
		srv.broadcastDispatch(3, "MESSAGE_REACTION_ADD", map[string]any{
			"user_id":    "7004",
			"channel_id": "7002",
			"message_id": "9998",
			"guild_id":   "7001",
			"emoji":      map[string]any{"name": "✅"},
		})

		select {
		case del := <-delCh:
			if del.ID != 9999 || del.Message == nil || !del.Message.IsPartial() {
				t.Fatalf("partial delete = %+v, want ID=9999 partial=true", del)
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for partial MESSAGE_DELETE")
		}

		select {
		case react := <-reactCh:
			if react.MessageID != 9998 || react.Message == nil || !react.Message.IsPartial() {
				t.Fatalf("partial reaction = %+v, want MessageID=9998 partial=true", react)
			}
			if name, _ := react.Emoji.Name.Get(); name != "✅" {
				t.Fatalf("emoji name = %q, want ✅", name)
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for partial MESSAGE_REACTION_ADD")
		}
	})
}

func TestOptionResolverAndModalValues(t *testing.T) {
	t.Parallel()

	// 1. SubcommandGroup + Subcommand hoisting + Resolved entities.
	slashJSON := `{
		"id": "9001",
		"application_id": "1001",
		"type": 2,
		"guild_id": "7001",
		"channel_id": "7002",
		"token": "tok_cmd",
		"version": 1,
		"data": {
			"id": "9100",
			"name": "admin",
			"type": 1,
			"resolved": {
				"users": {
					"2001": {"id": "2001", "username": "target_user", "discriminator": "0"}
				},
				"members": {
					"2001": {"roles": ["3001"], "nick": "TargetNick", "joined_at": "2024-01-01T00:00:00Z"}
				},
				"roles": {
					"3001": {"id": "3001", "name": "Mod", "permissions": "8"}
				},
				"channels": {
					"4001": {"id": "4001", "type": 0, "name": "logs", "guild_id": "7001"}
				},
				"attachments": {
					"5001": {"id": "5001", "filename": "audit.txt", "size": 128, "url": "https://cdn.example/audit.txt", "proxy_url": "https://media.example/audit.txt"}
				}
			},
			"options": [{
				"name": "roles",
				"type": 2,
				"options": [{
					"name": "assign",
					"type": 1,
					"options": [
						{"name": "target", "type": 6, "value": "2001"},
						{"name": "role", "type": 8, "value": "3001"},
						{"name": "channel", "type": 7, "value": "4001"},
						{"name": "file", "type": 11, "value": "5001"},
						{"name": "reason", "type": 3, "value": "promotion"},
						{"name": "count", "type": 4, "value": 3},
						{"name": "ratio", "type": 10, "value": 0.75},
						{"name": "dry_run", "type": 5, "value": true}
					]
				}]
			}]
		}
	}`

	var slashData types.InteractionData
	if err := jsonv2.Unmarshal([]byte(slashJSON), &slashData); err != nil {
		t.Fatalf("unmarshal slashJSON: %v", err)
	}
	client, err := discord.New("Bot token")
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	slashInter := &discord.Interaction{Client: client, Data: slashData}
	opts := slashInter.Options()

	if grp, ok := opts.SubcommandGroup(); !ok || grp != "roles" {
		t.Fatalf("SubcommandGroup = (%q, %v), want (roles, true)", grp, ok)
	}
	if sub, ok := opts.Subcommand(); !ok || sub != "assign" {
		t.Fatalf("Subcommand = (%q, %v), want (assign, true)", sub, ok)
	}
	if reason, ok := opts.String("reason"); !ok || reason != "promotion" {
		t.Fatalf("String(reason) = (%q, %v)", reason, ok)
	}
	if count, ok := opts.Int("count"); !ok || count != 3 {
		t.Fatalf("Int(count) = (%d, %v)", count, ok)
	}
	if ratio, ok := opts.Float("ratio"); !ok || ratio != 0.75 {
		t.Fatalf("Float(ratio) = (%v, %v)", ratio, ok)
	}
	if dry, ok := opts.Bool("dry_run"); !ok || !dry {
		t.Fatalf("Bool(dry_run) = (%v, %v)", dry, ok)
	}
	if u, ok := opts.User("target"); !ok || u.Username() != "target_user" {
		t.Fatalf("User(target) = (%+v, %v)", u, ok)
	}
	if m, ok := opts.Member("target"); !ok || m.DisplayName() != "TargetNick" || m.GuildID() != 7001 || m.User() == nil {
		t.Fatalf("Member(target) = (%+v, %v)", m, ok)
	}
	if role, ok := opts.Role("role"); !ok || role.Name != "Mod" {
		t.Fatalf("Role(role) = (%+v, %v)", role, ok)
	}
	if ch, ok := opts.Channel("channel"); !ok || ch.Name() != "logs" {
		t.Fatalf("Channel(channel) = (%+v, %v)", ch, ok)
	}
	if att, ok := opts.Attachment("file"); !ok || att.Filename != "audit.txt" {
		t.Fatalf("Attachment(file) = (%+v, %v)", att, ok)
	}

	// 2. Autocomplete Focused() extraction.
	autoJSON := `{
		"id": "9002",
		"application_id": "1001",
		"type": 4,
		"token": "tok_auto",
		"version": 1,
		"data": {
			"name": "search",
			"options": [
				{"name": "query", "type": 3, "value": "disc", "focused": true}
			]
		}
	}`
	var autoData types.InteractionData
	if err := jsonv2.Unmarshal([]byte(autoJSON), &autoData); err != nil {
		t.Fatalf("unmarshal autoJSON: %v", err)
	}
	autoInter := &discord.Interaction{Client: client, Data: autoData}
	name, typ, val, ok := autoInter.Options().Focused()
	if !ok || name != "query" || typ != types.OptionTypeString || val != "disc" {
		t.Fatalf("Focused() = (%q, %d, %q, %v)", name, typ, val, ok)
	}

	// 3. ModalSubmit with both v1 ActionRow TextInput and v2 Label inputs.
	modalJSON := `{
		"id": "9003",
		"application_id": "1001",
		"type": 5,
		"token": "tok_modal",
		"version": 1,
		"data": {
			"custom_id": "ticket_modal",
			"components": [
				{
					"type": 1,
					"components": [
						{"type": 4, "custom_id": "subject", "style": 1, "value": "Bug report"}
					]
				},
				{
					"type": 18,
					"label": "Severity",
					"component": {
						"type": 3,
						"custom_id": "severity",
						"values": ["high", "urgent"]
					}
				},
				{
					"type": 18,
					"label": "Screenshot",
					"component": {
						"type": 19,
						"custom_id": "logs_upload",
						"values": ["5551", "5552"]
					}
				}
			]
		}
	}`
	var modalData types.InteractionData
	if err := jsonv2.Unmarshal([]byte(modalJSON), &modalData); err != nil {
		t.Fatalf("unmarshal modalJSON: %v", err)
	}
	modalInter := &discord.Interaction{Client: client, Data: modalData}

	if subj, ok := modalInter.ModalValue("subject"); !ok || subj != "Bug report" {
		t.Fatalf("ModalValue(subject) = (%q, %v)", subj, ok)
	}
	if sevs, ok := modalInter.ModalValues("severity"); !ok || len(sevs) != 2 || sevs[0] != "high" || sevs[1] != "urgent" {
		t.Fatalf("ModalValues(severity) = (%v, %v)", sevs, ok)
	}
	if files, ok := modalInter.ModalValues("logs_upload"); !ok || len(files) != 2 || files[0] != "5551" || files[1] != "5552" {
		t.Fatalf("ModalValues(logs_upload) = (%v, %v)", files, ok)
	}
	if _, ok := modalInter.ModalValue("nonexistent"); ok {
		t.Fatal("expected ModalValue(nonexistent) == false")
	}
}

func TestMetricsRecorderIntegration(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var restCalls, gwEvents, gwHeartbeats, cacheHits, cacheMisses atomic.Int64
	hbCh := make(chan struct{}, 1)
	rec := &metrics.Funcs{
		RESTRequest:  func(string, string, int, time.Duration) { restCalls.Add(1) },
		GatewayEvent: func(int, string, time.Duration) { gwEvents.Add(1) },
		GatewayHeartbeat: func(int, time.Duration) {
			gwHeartbeats.Add(1)
			select {
			case hbCh <- struct{}{}:
			default:
			}
		},
		CacheAccess: func(_ string, hit bool) {
			if hit {
				cacheHits.Add(1)
			} else {
				cacheMisses.Add(1)
			}
		},
	}

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithMetrics(rec),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	readyCh := make(chan struct{}, 1)
	client.OnReady(func(*discord.ReadyEvent) {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	select {
	case <-readyCh:
	case <-ctx.Done():
		t.Fatal("timeout waiting for READY")
	}
	select {
	case <-hbCh:
	case <-ctx.Done():
		t.Fatal("timeout waiting for initial Gateway Heartbeat ACK")
	}

	if _, ok := client.SelfUser(); !ok {
		t.Fatal("expected cached SelfUser")
	}
	if _, _, err := client.State.Users.Get(ctx, 99999999); err != nil {
		t.Fatalf("Users.Get miss: %v", err)
	}
	if _, err := client.REST.GetGatewayBot(ctx); err != nil {
		t.Fatalf("GetGatewayBot: %v", err)
	}

	if restCalls.Load() < 2 {
		t.Fatalf("expected >= 2 REST metric calls, got %d", restCalls.Load())
	}
	if gwEvents.Load() < 1 || gwHeartbeats.Load() < 1 {
		t.Fatalf("expected >= 1 gateway event & heartbeat metrics, got ev=%d hb=%d", gwEvents.Load(), gwHeartbeats.Load())
	}
	if cacheHits.Load() < 1 || cacheMisses.Load() < 1 {
		t.Fatalf("expected >= 1 cache hit and miss, got hits=%d misses=%d", cacheHits.Load(), cacheMisses.Load())
	}
}

type failingCacheStore[K comparable, V any] struct {
	err error
}

func (f failingCacheStore[K, V]) Get(ctx context.Context, _ K) (V, bool, error) {
	var zero V
	if err := ctx.Err(); err != nil {
		return zero, false, err
	}
	return zero, false, f.err
}

func (f failingCacheStore[K, V]) Set(context.Context, K, V) error              { return f.err }
func (f failingCacheStore[K, V]) Delete(context.Context, K) error              { return f.err }
func (f failingCacheStore[K, V]) Clear(context.Context) error                  { return f.err }
func (f failingCacheStore[K, V]) Len(context.Context) (int, error)             { return 0, f.err }
func (f failingCacheStore[K, V]) Range(context.Context, func(K, V) bool) error { return f.err }
func (f failingCacheStore[K, V]) Sweep(context.Context, func(K, V, time.Time) bool) (int, error) {
	return 0, f.err
}

func TestCacheCtxAndLatestCtxPropagateErrors(t *testing.T) {
	t.Parallel()

	errStoreDown := errors.New("backing store unreachable")
	cfg := cache.Config{
		Guilds:   cache.EntityConfig[snowflake.ID, types.GuildData]{Store: failingCacheStore[snowflake.ID, types.GuildData]{err: errStoreDown}},
		Channels: cache.EntityConfig[snowflake.ID, types.ChannelData]{Store: failingCacheStore[snowflake.ID, types.ChannelData]{err: errStoreDown}},
		Users:    cache.EntityConfig[snowflake.ID, types.UserData]{Store: failingCacheStore[snowflake.ID, types.UserData]{err: errStoreDown}},
		Members:  cache.EntityConfig[cache.CompositeKey, types.MemberData]{Store: failingCacheStore[cache.CompositeKey, types.MemberData]{err: errStoreDown}},
		Roles:    cache.EntityConfig[cache.CompositeKey, types.RoleData]{Store: failingCacheStore[cache.CompositeKey, types.RoleData]{err: errStoreDown}},
		Messages: cache.EntityConfig[cache.CompositeKey, types.MessageData]{Store: failingCacheStore[cache.CompositeKey, types.MessageData]{err: errStoreDown}},
	}

	client, err := discord.New("Bot token", discord.WithCacheConfig(cfg))
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}

	ctx := context.Background()
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if _, ok := client.Guilds.Cache(1); ok {
		t.Fatal("Guilds.Cache should return false on store error")
	}
	if _, ok, err := client.Guilds.CacheCtx(ctx, 1); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Guilds.CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, _, err := client.Guilds.CacheCtx(canceledCtx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("Guilds.CacheCtx(canceled) err = %v, want context.Canceled", err)
	}
	if _, ok, err := client.Channels.CacheCtx(ctx, 2); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Channels.CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := client.Users.CacheCtx(ctx, 3); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Users.CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := client.Messages.CacheCtx(ctx, 2, 4); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Messages.CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}

	guild := &discord.Guild{Client: client, Data: types.GuildData{ID: 1}}
	channel := &discord.Channel{Client: client, Data: types.ChannelData{ID: 2}}
	user := &discord.User{Client: client, Data: types.UserData{ID: 3}}
	member := &discord.Member{Client: client, Data: types.MemberData{GuildID: 1, User: &types.UserData{ID: 3}}}
	message := &discord.Message{Client: client, Data: types.MessageData{ID: 4, ChannelID: 2}}

	if _, ok := member.Latest(); ok {
		t.Fatal("Member.Latest should return false on store error")
	}
	if _, ok, err := guild.LatestCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Guild.LatestCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := channel.LatestCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Channel.LatestCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := user.LatestCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("User.LatestCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := member.LatestCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Member.LatestCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := message.LatestCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Message.LatestCtx = (%v, %v), want errStoreDown", ok, err)
	}

	if _, ok, err := guild.Members().CacheCtx(ctx, 3); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Guild.Members().CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := guild.Roles().CacheCtx(ctx, 5); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Guild.Roles().CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := channel.Messages().CacheCtx(ctx, 4); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Channel.Messages().CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
	if _, ok, err := message.Reactions().CacheCtx(ctx); ok || !errors.Is(err, errStoreDown) {
		t.Fatalf("Message.Reactions().CacheCtx = (%v, %v), want errStoreDown", ok, err)
	}
}

func TestWithGatewayHandlerQueueSize(t *testing.T) {
	t.Parallel()

	if _, err := discord.New("Bot token", discord.WithGatewayHandlerQueueSize(-1)); err == nil {
		t.Fatal("expected error for negative WithGatewayHandlerQueueSize")
	}

	srv := newMockGatewayREST(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot fake-token",
		discord.WithIntents(bitfield.IntentGuilds),
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
		discord.WithGatewayHandlerQueueSize(16),
	)
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// Connect must wait until queued READY dispatch ran HandleGatewayDispatch.
	if client.ApplicationID() != 1001 {
		t.Fatalf("ApplicationID() = %d, want 1001", client.ApplicationID())
	}
	if u, ok := client.SelfUser(); !ok || u.ID() != 1001 {
		t.Fatalf("SelfUser() = (%+v, %v), want ID 1001", u, ok)
	}
}
