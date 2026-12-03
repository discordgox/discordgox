package discord_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	jsonv2 "encoding/json/v2"
	"net"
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
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/discordgox/discordgox/voice"
	"github.com/klauspost/compress/zstd"
)

type lifecycleVoiceServer struct {
	wsURL       string
	identCh     chan voice.IdentifyData
	blockReady  chan struct{}
	closeAll    func()
	secretKey   [32]byte
	dropAllConn func()
}

func startLifecycleVoiceServer(t *testing.T, holdReady bool) *lifecycleVoiceServer {
	t.Helper()
	var key [32]byte
	_, _ = rand.Read(key[:])

	udpSrv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, rerr := udpSrv.ReadFromUDP(buf)
			if rerr != nil {
				return
			}
			if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(buf[0:2]) == 1 {
				var resp [voice.IPDiscoveryPacketSize]byte
				binary.BigEndian.PutUint16(resp[0:2], 2)
				binary.BigEndian.PutUint16(resp[2:4], 70)
				copy(resp[4:8], buf[4:8])
				copy(resp[8:72], addr.IP.String())
				binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
				_, _ = udpSrv.WriteToUDP(resp[:], addr)
			}
		}
	}()

	udpPort := udpSrv.LocalAddr().(*net.UDPAddr).Port
	identCh := make(chan voice.IdentifyData, 8)
	var blockReady chan struct{}
	if holdReady {
		blockReady = make(chan struct{})
	}
	var mu sync.Mutex
	var conns []*websocket.Conn

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		mu.Lock()
		conns = append(conns, conn)
		mu.Unlock()
		defer conn.CloseNow()

		ctx := r.Context()
		hello, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHello, "d": map[string]any{"heartbeat_interval": 2500}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var pkt voice.VoicePacket
			if err := jsonv2.Unmarshal(raw, &pkt); err != nil {
				continue
			}
			switch pkt.Op {
			case voice.OpHeartbeat:
				ack, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHeartbeatACK, "d": nil})
				_ = conn.Write(ctx, websocket.MessageText, ack)
			case voice.OpIdentify:
				var id voice.IdentifyData
				_ = jsonv2.Unmarshal(pkt.Data, &id)
				select {
				case identCh <- id:
				default:
				}
				if blockReady != nil {
					select {
					case <-blockReady:
					case <-ctx.Done():
						return
					}
				}
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  4321,
						"ip":    "127.0.0.1",
						"port":  udpPort,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSONVoice(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(key[:]),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			}
		}
	}))

	s := &lifecycleVoiceServer{
		wsURL:      "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		identCh:    identCh,
		blockReady: blockReady,
		secretKey:  key,
		closeAll: func() {
			wsSrv.Close()
			_ = udpSrv.Close()
		},
		dropAllConn: func() {
			mu.Lock()
			for _, c := range conns {
				_ = c.Close(websocket.StatusNormalClosure, "drop")
			}
			mu.Unlock()
		},
	}
	t.Cleanup(s.closeAll)
	return s
}

func startLifecycleGateway(
	t *testing.T,
	onOp4 func(guildID snowflake.ID, chID *snowflake.ID, send func(any)),
) (*httptest.Server, func(any)) {
	t.Helper()
	sendCh := make(chan any, 64)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v10/gateway/bot":
			w.Header().Set("Content-Type", "application/json")
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"url":    "ws" + strings.TrimPrefix(srv.URL, "http") + "/gateway",
				"shards": 1,
				"session_start_limit": map[string]any{
					"total": 1000, "remaining": 999, "reset_after": 10000, "max_concurrency": 1,
				},
			})
		case "/gateway":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			var buf bytes.Buffer
			zenc, _ := zstd.NewWriter(&buf)
			defer zenc.Close()
			sendCh <- map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 2500}}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()

			go func() {
				defer cancel()
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						return
					}
					var full struct {
						Op types.GatewayOpcode `json:"op"`
						D  struct {
							GuildID   snowflake.ID  `json:"guild_id"`
							ChannelID *snowflake.ID `json:"channel_id"`
						} `json:"d"`
					}
					_ = jsonv2.Unmarshal(raw, &full)
					switch full.Op {
					case types.GatewayOpHeartbeat:
						sendCh <- map[string]any{"op": 11}
					case types.GatewayOpIdentify:
						sendCh <- map[string]any{
							"op": 0, "t": "READY", "s": 1,
							"d": map[string]any{
								"v": 10, "guilds": []any{}, "session_id": "s1",
								"resume_gateway_url": "ws://" + r.Host + "/gateway",
								"user":               map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
							},
						}
					case types.GatewayOpVoiceStateUpdate:
						if onOp4 != nil {
							onOp4(full.D.GuildID, full.D.ChannelID, func(p any) {
								select {
								case sendCh <- p:
								case <-ctx.Done():
								}
							})
						}
					}
				}
			}()

			for {
				select {
				case p := <-sendCh:
					raw, _ := jsonv2.Marshal(p)
					buf.Reset()
					_, _ = zenc.Write(raw)
					_ = zenc.Flush()
					if err := conn.Write(ctx, websocket.MessageBinary, append([]byte(nil), buf.Bytes()...)); err != nil {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func(p any) {
		select {
		case sendCh <- p:
		default:
		}
	}
}

func TestJoinVoiceSameGuildMoveChannelFilterAndNullEndpoint(t *testing.T) {
	t.Parallel()

	vsrv := startLifecycleVoiceServer(t, false)
	const guildID snowflake.ID = 7001
	const ch1 snowflake.ID = 7002
	const ch2 snowflake.ID = 7003
	const wrongCh snowflake.ID = 7999

	var seq atomic.Int64
	seq.Store(1)
	var nullCleanupCount atomic.Int32

	gwSrv, pushGW := startLifecycleGateway(t, func(gid snowflake.ID, chID *snowflake.ID, send func(any)) {
		if chID == nil {
			nullCleanupCount.Add(1)
			return
		}
		if *chID == ch1 {
			// Emit stale null + wrong channel first; JoinVoice must ignore both until ch1 arrives.
			send(map[string]any{
				"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
				"d": map[string]any{"guild_id": gid.String(), "channel_id": nil, "user_id": "1001", "session_id": "stale_null"},
			})
			send(map[string]any{
				"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
				"d": map[string]any{"guild_id": gid.String(), "channel_id": wrongCh.String(), "user_id": "1001", "session_id": "wrong_ch"},
			})
			send(map[string]any{
				"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
				"d": map[string]any{"guild_id": gid.String(), "channel_id": ch1.String(), "user_id": "1001", "session_id": "sess_ch1"},
			})
			send(map[string]any{
				"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq.Add(1),
				"d": map[string]any{"token": "tok1", "guild_id": gid.String(), "endpoint": vsrv.wsURL},
			})
		} else if *chID == ch2 {
			// Same voice server move: emit ONLY VOICE_STATE_UPDATE (no VOICE_SERVER_UPDATE).
			send(map[string]any{
				"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
				"d": map[string]any{"guild_id": gid.String(), "channel_id": ch2.String(), "user_id": "1001", "session_id": "sess_ch2"},
			})
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildVoiceStates),
		discord.WithRESTOptions(rest.WithBaseURL(gwSrv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// 1. Initial join must ignore stale/wrong-channel VOICE_STATE_UPDATE and use sess_ch1.
	vc1, err := client.JoinVoice(ctx, guildID, ch1)
	if err != nil {
		t.Fatalf("JoinVoice(ch1): %v", err)
	}
	if vc1.SessionID() != "sess_ch1" || vc1.ChannelID() != ch1 {
		t.Fatalf("vc1 = (ch=%d, sess=%q), want (%d, sess_ch1)", vc1.ChannelID(), vc1.SessionID(), ch1)
	}
	<-vsrv.identCh

	// 2. Move within same guild without VOICE_SERVER_UPDATE must succeed and reuse vc1.
	vc2, err := client.JoinVoice(ctx, guildID, ch2)
	if err != nil {
		t.Fatalf("JoinVoice(ch2 move): %v", err)
	}
	if vc2 != vc1 {
		t.Fatal("expected same-guild move to reuse existing *voice.Connection")
	}
	if vc1.ChannelID() != ch2 || vc1.SessionID() != "sess_ch2" {
		t.Fatalf("vc1 after move = (ch=%d, sess=%q), want (%d, sess_ch2)", vc1.ChannelID(), vc1.SessionID(), ch2)
	}

	// 3. Timed-out move must NOT kick bot with Op 4 channel_id: null.
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer timeoutCancel()
	if _, err := client.JoinVoice(timeoutCtx, guildID, 7004); err == nil {
		t.Fatal("expected timeout error on unacknowledged move")
	}
	time.Sleep(30 * time.Millisecond)
	if n := nullCleanupCount.Load(); n != 0 {
		t.Fatalf("nullCleanupCount = %d after move timeout, want 0", n)
	}
	if _, ok := client.VoiceConnection(guildID); !ok {
		t.Fatal("expected active VoiceConnection preserved after move timeout")
	}

	// 4. VOICE_SERVER_UPDATE with endpoint: null must suspend reconnects until new endpoint arrives.
	pushGW(map[string]any{
		"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq.Add(1),
		"d": map[string]any{"token": "tok_null", "guild_id": guildID.String(), "endpoint": nil},
	})
	time.Sleep(60 * time.Millisecond)
	// Drain any prior ident signals, verify none arrive while suspended.
	for len(vsrv.identCh) > 0 {
		<-vsrv.identCh
	}
	time.Sleep(80 * time.Millisecond)
	if len(vsrv.identCh) != 0 {
		t.Fatalf("unexpected voice Identify while suspended with endpoint: null")
	}
	if vc1.Endpoint() != "" {
		t.Fatalf("vc1.Endpoint() = %q after endpoint: null, want empty", vc1.Endpoint())
	}

	// Resupply endpoint and confirm reconnect succeeds.
	pushGW(map[string]any{
		"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq.Add(1),
		"d": map[string]any{"token": "tok_resumed", "guild_id": guildID.String(), "endpoint": vsrv.wsURL},
	})
	select {
	case id := <-vsrv.identCh:
		if id.Token != "tok_resumed" {
			t.Fatalf("ident token = %q, want tok_resumed", id.Token)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect after non-null endpoint update")
	}
}

func TestJoinVoiceRacesWithLeaveVoiceAndCloseDuringConnect(t *testing.T) {
	t.Parallel()

	vsrv := startLifecycleVoiceServer(t, true) // holds before OpReady so vc.Connect blocks!
	const guildID snowflake.ID = 7101
	const ch1 snowflake.ID = 7102

	var seq atomic.Int64
	seq.Store(1)
	identStarted := make(chan struct{}, 4)

	gwSrv, _ := startLifecycleGateway(t, func(gid snowflake.ID, chID *snowflake.ID, send func(any)) {
		if chID == nil {
			return
		}
		send(map[string]any{
			"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
			"d": map[string]any{"guild_id": gid.String(), "channel_id": ch1.String(), "user_id": "1001", "session_id": "s_race"},
		})
		send(map[string]any{
			"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq.Add(1),
			"d": map[string]any{"token": "t_race", "guild_id": gid.String(), "endpoint": vsrv.wsURL},
		})
	})

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildVoiceStates),
		discord.WithRESTOptions(rest.WithBaseURL(gwSrv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// Start JoinVoice; wait until voice WS Identify arrives (meaning vc.Connect is in flight).
	joinErr := make(chan error, 1)
	go func() {
		_, jerr := client.JoinVoice(ctx, guildID, ch1)
		joinErr <- jerr
	}()

	select {
	case <-vsrv.identCh:
		select {
		case identStarted <- struct{}{}:
		default:
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for voice Identify")
	}
	<-identStarted

	// Calling LeaveVoice while vc.Connect is blocked must close vc, clear map, and unblock JoinVoice.
	if err := client.LeaveVoice(ctx, guildID); err != nil {
		t.Fatalf("LeaveVoice during Connect: %v", err)
	}
	select {
	case err := <-joinErr:
		if err == nil {
			t.Fatal("expected JoinVoice to fail when interrupted by LeaveVoice")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for interrupted JoinVoice to exit")
	}
	if vc, ok := client.VoiceConnection(guildID); ok || vc != nil {
		t.Fatalf("expected no active voice connection after LeaveVoice, got %+v", vc)
	}

	// Client.Close during in-flight JoinVoice must also leave zero active connections.
	joinErr2 := make(chan error, 1)
	go func() {
		_, jerr := client.JoinVoice(ctx, guildID, ch1)
		joinErr2 <- jerr
	}()
	select {
	case <-vsrv.identCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for second voice Identify")
	}
	if err := client.Close(context.Background()); err != nil {
		t.Fatalf("Client.Close: %v", err)
	}
	select {
	case err := <-joinErr2:
		if err == nil {
			t.Fatal("expected JoinVoice to fail when Client.Close ran concurrently")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for second interrupted JoinVoice to exit")
	}
	if vc, ok := client.VoiceConnection(guildID); ok || vc != nil {
		t.Fatalf("expected no leaked voice connection after Client.Close, got %+v", vc)
	}
}
