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

func TestClientJoinVoiceAndLeave(t *testing.T) {
	t.Parallel()

	// 1. Mock Voice UDP + Voice Gateway WS v8.
	udpSrv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpSrv.Close()

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	srvCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatal(err)
	}
	opusFromClient := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := udpSrv.ReadFromUDP(buf)
			if err != nil {
				return
			}
			pkt := buf[:n]
			if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(pkt[0:2]) == 1 {
				var resp [voice.IPDiscoveryPacketSize]byte
				binary.BigEndian.PutUint16(resp[0:2], 2)
				binary.BigEndian.PutUint16(resp[2:4], 70)
				copy(resp[4:8], pkt[4:8])
				copy(resp[8:72], addr.IP.String())
				binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
				_, _ = udpSrv.WriteToUDP(resp[:], addr)
				continue
			}
			if n > 12 && (pkt[0]>>6) == 2 {
				if opened, err := srvCipher.OpenRTP(pkt); err == nil {
					select {
					case opusFromClient <- opened.Payload:
					default:
					}
				}
			}
		}
	}()

	voiceWS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		hello, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHello, "d": map[string]any{"heartbeat_interval": 2000}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var pkt voice.VoicePacket
			_ = jsonv2.Unmarshal(raw, &pkt)
			switch pkt.Op {
			case voice.OpHeartbeat:
				ack, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHeartbeatACK, "d": nil})
				_ = conn.Write(ctx, websocket.MessageText, ack)
			case voice.OpIdentify:
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  4444,
						"ip":    "127.0.0.1",
						"port":  udpSrv.LocalAddr().(*net.UDPAddr).Port,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSONVoice(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(secretKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			}
		}
	}))
	defer voiceWS.Close()

	// 2. Main Discord REST + Gateway WS that intercepts Opcode 4 and sends VOICE_STATE_UPDATE + VOICE_SERVER_UPDATE.
	const guildID snowflake.ID = 7701
	const channelID snowflake.ID = 7702

	var mainSrv *httptest.Server
	leftChannel := make(chan struct{}, 1)
	mainSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v10/gateway/bot":
			w.Header().Set("Content-Type", "application/json")
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"url":    "ws" + strings.TrimPrefix(mainSrv.URL, "http") + "/gateway",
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
			sendCh := make(chan any, 16)
			sendCh <- map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 2500}}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()

			go func() {
				defer cancel()
				seq := 1
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						return
					}
					var env struct {
						Op types.GatewayOpcode `json:"op"`
						D  map[string]any      `json:"d"`
					}
					_ = jsonv2.Unmarshal(raw, &env)
					switch env.Op {
					case types.GatewayOpHeartbeat:
						sendCh <- map[string]any{"op": 11}
					case types.GatewayOpIdentify:
						sendCh <- map[string]any{
							"op": 0, "t": "READY", "s": seq,
							"d": map[string]any{
								"v": 10, "guilds": []any{}, "session_id": "s1",
								"resume_gateway_url": "ws://" + r.Host + "/gateway",
								"user":               map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
							},
						}
						seq++
					case types.GatewayOpVoiceStateUpdate:
						if env.D["channel_id"] == nil {
							select {
							case leftChannel <- struct{}{}:
							default:
							}
							continue
						}
						sendCh <- map[string]any{
							"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq,
							"d": map[string]any{
								"guild_id":   guildID.String(),
								"channel_id": channelID.String(),
								"user_id":    "1001",
								"session_id": "v_sess_1",
								"deaf":       false, "mute": false, "self_deaf": false, "self_mute": false, "self_video": false, "suppress": false,
							},
						}
						seq++
						sendCh <- map[string]any{
							"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq,
							"d": map[string]any{
								"token":    "v_tok_1",
								"guild_id": guildID.String(),
								"endpoint": "ws" + strings.TrimPrefix(voiceWS.URL, "http"),
							},
						}
						seq++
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
	defer mainSrv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildVoiceStates),
		discord.WithRESTOptions(rest.WithBaseURL(mainSrv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	vc, err := client.JoinVoice(ctx, guildID, channelID)
	if err != nil {
		t.Fatalf("JoinVoice: %v", err)
	}
	if got, ok := client.VoiceConnection(guildID); !ok || got != vc {
		t.Fatalf("VoiceConnection = (%v, %v)", got, ok)
	}

	if err := vc.SendOpus([]byte("joined-audio")); err != nil {
		t.Fatalf("SendOpus: %v", err)
	}
	select {
	case got := <-opusFromClient:
		if string(got) != "joined-audio" {
			t.Fatalf("opus = %q", got)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for opus after JoinVoice")
	}

	if err := client.LeaveVoice(ctx, guildID); err != nil {
		t.Fatalf("LeaveVoice: %v", err)
	}
	if _, ok := client.VoiceConnection(guildID); ok {
		t.Fatal("expected VoiceConnection cleared after LeaveVoice")
	}
	select {
	case <-leftChannel:
	case <-ctx.Done():
		t.Fatal("timed out waiting for Op 4 null channel_id on LeaveVoice")
	}
}

func mustJSONVoice(t *testing.T, v any) []byte {
	t.Helper()
	b, err := jsonv2.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
