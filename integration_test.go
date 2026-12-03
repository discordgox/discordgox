package discord_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/builders"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/router"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/discordgox/discordgox/voice"
	"github.com/klauspost/compress/zstd"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const modulePrefix = "github.com/discordgox/discordgox"

// assertNoLibraryGoroutineLeaks polls runtime.Stack until all non-test goroutines
// originating from github.com/discordgox/discordgox have terminated, or fails after 2s.
func assertNoLibraryGoroutineLeaks(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		leaked := findLeakedLibraryGoroutines()
		if len(leaked) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("detected %d leaked library goroutine(s):\n%s", len(leaked), strings.Join(leaked, "\n\n"))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func findLeakedLibraryGoroutines() []string {
	size := 64 * 1024
	var raw string
	for {
		buf := make([]byte, size)
		n := runtime.Stack(buf, true)
		if n < len(buf) || size >= 4*1024*1024 {
			raw = string(buf[:n])
			break
		}
		size *= 2
	}

	var leaked []string
	for _, block := range strings.Split(raw, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" || !strings.Contains(block, modulePrefix) {
			continue
		}
		if strings.Contains(block, "assertNoLibraryGoroutineLeaks") || strings.Contains(block, "findLeakedLibraryGoroutines") {
			continue
		}
		lines := strings.Split(block, "\n")
		hasProdFrame := false
		for i := 1; i+1 < len(lines); i += 2 {
			fnLine := strings.TrimSpace(lines[i])
			fileLine := strings.TrimSpace(lines[i+1])
			if strings.Contains(fnLine, modulePrefix) && !strings.Contains(fileLine, "_test.go:") {
				hasProdFrame = true
				break
			}
		}
		if hasProdFrame {
			leaked = append(leaked, block)
		}
	}
	return leaked
}

type readerOnly struct {
	r io.Reader
}

func (ro readerOnly) Read(p []byte) (int, error) {
	return ro.r.Read(p)
}

func TestChaosGatewayFaultReconnectAndZeroLeak(t *testing.T) {
	var attempts atomic.Int32
	var resumed atomic.Bool
	var delivered atomic.Int32
	doneBurst := make(chan struct{})
	var closeBurstOnce sync.Once

	func() {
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
				attempt := attempts.Add(1)
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()

				var buf bytes.Buffer
				zenc, _ := zstd.NewWriter(&buf, zstd.WithEncoderConcurrency(1))
				defer zenc.Close()
				sendCompressed := func(v any) error {
					raw, mErr := jsonv2.Marshal(v)
					if mErr != nil {
						return mErr
					}
					buf.Reset()
					if _, wErr := zenc.Write(raw); wErr != nil {
						return wErr
					}
					if fErr := zenc.Flush(); fErr != nil {
						return fErr
					}
					return conn.Write(r.Context(), websocket.MessageBinary, append([]byte(nil), buf.Bytes()...))
				}

				_ = sendCompressed(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 5000}})

				for {
					_, raw, rErr := conn.Read(r.Context())
					if rErr != nil {
						return
					}
					var frame struct {
						Op types.GatewayOpcode `json:"op"`
					}
					_ = jsonv2.Unmarshal(raw, &frame)
					switch frame.Op {
					case types.GatewayOpHeartbeat:
						_ = sendCompressed(map[string]any{"op": 11})
					case types.GatewayOpIdentify:
						if attempt == 1 {
							// Abrupt drop before READY -> shard must recover with backoff.
							_ = conn.CloseNow()
							return
						}
						_ = sendCompressed(map[string]any{
							"op": 0, "t": "READY", "s": 1,
							"d": map[string]any{
								"v": 10, "guilds": []any{}, "session_id": "sess_chaos",
								"resume_gateway_url": "ws://" + r.Host + "/gateway",
								"user":               map[string]any{"id": "1001", "username": "chaos", "discriminator": "0", "bot": true},
							},
						})
						// Wait briefly so Connect() unblocks cleanly, then send Op 7 Reconnect.
						time.Sleep(30 * time.Millisecond)
						_ = sendCompressed(map[string]any{"op": 7, "d": nil})
					case types.GatewayOpResume:
						resumed.Store(true)
						_ = sendCompressed(map[string]any{"op": 0, "t": "RESUMED", "s": 2, "d": map[string]any{}})
						for i := range 6 {
							chID := snowflake.ID(200 + (i % 3))
							msgID := snowflake.ID(3000 + i)
							_ = sendCompressed(map[string]any{
								"op": 0, "t": "MESSAGE_CREATE", "s": 3 + i,
								"d": map[string]any{
									"id": msgID.String(), "channel_id": chID.String(), "guild_id": "100",
									"content": "chaos", "timestamp": "2026-01-01T00:00:00Z",
									"type": 0, "tts": false, "mention_everyone": false, "pinned": false,
								},
							})
						}
					}
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		client, err := discord.New("Bot chaos-token",
			discord.WithIntents(bitfield.IntentGuilds|bitfield.IntentGuildMessages),
			discord.WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")),
			discord.WithOrderedChannelEvents(4),
			discord.WithSweeper(cache.SweeperConfig{Interval: 10 * time.Millisecond}),
			discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
		)
		if err != nil {
			t.Fatalf("discord.New: %v", err)
		}
		defer func() { _ = client.Close(context.Background()) }()

		client.OnMessageCreate(func(_ *discord.MessageCreateEvent) {
			if delivered.Add(1) == 6 {
				closeBurstOnce.Do(func() { close(doneBurst) })
			}
		})

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := client.Connect(ctx); err != nil {
			t.Fatalf("Connect failed after chaos drop: %v", err)
		}

		select {
		case <-doneBurst:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for resumed burst (delivered=%d resumed=%v)", delivered.Load(), resumed.Load())
		}
		if err := client.Close(context.Background()); err != nil {
			t.Fatalf("Client.Close: %v", err)
		}
	}()

	if !resumed.Load() {
		t.Fatal("expected shard to issue Op 6 Resume after Op 7 Reconnect")
	}
	assertNoLibraryGoroutineLeaks(t)
}

func TestChaosRESTFaultStormAndMultipartNonRewindable(t *testing.T) {
	func() {
		var userHits atomic.Int32
		var fileHits atomic.Int32
		var streamHits atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/api/v10")
			w.Header().Set("Content-Type", "application/json")
			switch path {
			case "/users/@me":
				switch userHits.Add(1) {
				case 1:
					w.Header().Set("Retry-After", "0.01")
					w.Header().Set("X-RateLimit-Reset-After", "0.01")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"message":"You are being rate limited.","retry_after":0.01,"global":false}`))
				case 2:
					w.WriteHeader(http.StatusBadGateway)
				case 3:
					w.WriteHeader(http.StatusServiceUnavailable)
				default:
					_, _ = w.Write([]byte(`{"id":"42","username":"chaosbot","discriminator":"0"}`))
				}
			case "/channels/100/messages":
				_, _ = io.ReadAll(r.Body)
				if fileHits.Add(1) == 1 {
					w.Header().Set("Retry-After", "0.01")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"message":"rate limited","retry_after":0.01}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"501","channel_id":"100","content":"ok"}`))
			case "/channels/200/messages":
				_, _ = io.ReadAll(r.Body)
				streamHits.Add(1)
				w.Header().Set("Retry-After", "0.01")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"message":"rate limited","retry_after":0.01}`))
			case "/channels/300/messages":
				_, _ = io.ReadAll(r.Body)
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		rc := rest.New("Bot test", rest.WithBaseURL(srv.URL+"/api"), rest.WithMaxRetries(5), rest.WithRateLimitOffset(0))
		ctx := context.Background()

		// 1. JSON endpoint recovers from 429 -> 502 -> 503 -> 200.
		u, err := rc.GetCurrentUser(ctx)
		if err != nil || u.Username != "chaosbot" {
			t.Fatalf("GetCurrentUser after storm = (%v, %v)", u, err)
		}
		if userHits.Load() != 4 {
			t.Fatalf("expected 4 attempts for storm recovery, got %d", userHits.Load())
		}

		// 2. Rewindable FileFromPath survives 429 retry cleanly.
		tmpPath := filepath.Join(t.TempDir(), "upload.txt")
		if err := os.WriteFile(tmpPath, []byte("rewindable-file-content"), 0o600); err != nil {
			t.Fatal(err)
		}
		f := rest.FileFromPath(tmpPath)
		f.Name = "upload.txt"
		msg, err := rc.CreateMessage(ctx, 100, rest.CreateMessageParams{
			Content: option.Some("file retry"),
			Files:   []rest.File{f},
		})
		if err != nil || msg.ID != 501 {
			t.Fatalf("CreateMessage FileFromPath retry = (%v, %v)", msg, err)
		}

		// 3. Non-rewindable stream returns ErrBodyNotRewindable cleanly on retry.
		_, err = rc.CreateMessage(ctx, 200, rest.CreateMessageParams{
			Content: option.Some("non-rewindable"),
			Files: []rest.File{{
				Name:   "stream.bin",
				Reader: readerOnly{r: strings.NewReader("streaming-payload")},
				Stream: true,
			}},
		})
		if !errors.Is(err, rest.ErrBodyNotRewindable) {
			t.Fatalf("expected ErrBodyNotRewindable, got %v", err)
		}
		if streamHits.Load() != 1 {
			t.Fatalf("expected single attempt before ErrBodyNotRewindable, got %d", streamHits.Load())
		}

		// 4. Context deadline aborts in-flight streaming request without leaking StreamMultipart pipe goroutine.
		cancelCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		_, err = rc.CreateMessage(cancelCtx, 300, rest.CreateMessageParams{
			Content: option.Some("cancel-stream"),
			Files: []rest.File{{
				Name:   "cancel.bin",
				Reader: readerOnly{r: strings.NewReader(strings.Repeat("x", 1024))},
				Stream: true,
			}},
		})
		if err == nil {
			t.Fatal("expected error from canceled in-flight request")
		}
	}()

	assertNoLibraryGoroutineLeaks(t)
}

func TestChaosCollectorsSweeperAndConcurrentCloseZeroLeak(t *testing.T) {
	func() {
		client, err := discord.New("Bot concurrent-close",
			discord.WithOrderedChannelEvents(4),
			discord.WithSweeper(cache.SweeperConfig{
				Interval:        10 * time.Millisecond,
				MessageLifetime: time.Millisecond,
			}),
		)
		if err != nil {
			t.Fatalf("discord.New: %v", err)
		}

		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
				defer cancel()
				col := collectors.New(ctx, collectors.Options[int]{
					IdleTimeout: 15 * time.Millisecond,
					Max:         3,
				}, nil)
				col.Push(1)
				<-col.Done()
			}()
		}

		// Concurrent Close calls under -race must be idempotent and panic-free.
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = client.Close(context.Background())
			}()
		}
		wg.Wait()
	}()

	assertNoLibraryGoroutineLeaks(t)
}

func TestChaosVoiceMalformedUDPAndCloseZeroLeak(t *testing.T) {
	func() {
		udpSrv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		if err != nil {
			t.Fatalf("ListenUDP: %v", err)
		}
		defer udpSrv.Close()

		secretKey := make([]byte, 32)
		_, _ = rand.Read(secretKey)
		srvCipher, _ := voice.NewAES256GCMRTPCipher(secretKey)

		clientAddrCh := make(chan *net.UDPAddr, 1)
		var stopUDP atomic.Bool
		var udpWG sync.WaitGroup
		udpWG.Add(1)
		go func() {
			defer udpWG.Done()
			buf := make([]byte, 2048)
			for !stopUDP.Load() {
				_ = udpSrv.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
				n, addr, rErr := udpSrv.ReadFromUDP(buf)
				if rErr != nil {
					continue
				}
				if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(buf[0:2]) == 1 {
					var resp [voice.IPDiscoveryPacketSize]byte
					binary.BigEndian.PutUint16(resp[0:2], 2)
					binary.BigEndian.PutUint16(resp[2:4], 70)
					copy(resp[4:8], buf[4:8])
					copy(resp[8:72], addr.IP.String())
					binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
					_, _ = udpSrv.WriteToUDP(resp[:], addr)
					select {
					case clientAddrCh <- addr:
					default:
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
					sdBytes, _ := jsonv2.Marshal(voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(secretKey),
					})
					sd, _ := jsonv2.Marshal(voice.VoicePacket{
						Op:   voice.OpSessionDescription,
						Data: sdBytes,
					})
					_ = conn.Write(ctx, websocket.MessageText, sd)
				}
			}
		}))
		defer voiceWS.Close()

		vc := voice.NewConnection(voice.Config{
			GuildID:          100,
			ChannelID:        200,
			UserID:           300,
			SessionID:        "v-sess",
			Endpoint:         "ws" + strings.TrimPrefix(voiceWS.URL, "http"),
			Token:            "v-tok",
			HandshakeTimeout: 5 * time.Second,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := vc.Connect(ctx); err != nil {
			stopUDP.Store(true)
			udpWG.Wait()
			t.Fatalf("voice.Connect: %v", err)
		}

		// Blast malformed, truncated, and corrupted RTP packets plus 1 valid RTP packet.
		if err := vc.SendOpus([]byte{0xF8, 0xFF, 0xFE}); err != nil {
			t.Fatalf("SendOpus: %v", err)
		}
		select {
		case cAddr := <-clientAddrCh:
			for _, bad := range [][]byte{
				{},
				{0x00, 0x01, 0x02},
				bytes.Repeat([]byte{0xFF}, 40),
				append([]byte{0x90, 0x78}, make([]byte, 48)...),
			} {
				_, _ = udpSrv.WriteToUDP(bad, cAddr)
			}
			validPkt, _ := srvCipher.SealRTP(nil, voice.NewOpusRTPHeader(1, 960, 7777).Encode(), []byte("ok"), 1)
			_, _ = udpSrv.WriteToUDP(validPkt, cAddr)
		case <-ctx.Done():
			t.Fatal("timed out waiting for client UDP packet")
		}

		stopUDP.Store(true)
		_ = vc.Close(context.Background())
		udpWG.Wait()
	}()

	assertNoLibraryGoroutineLeaks(t)
}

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

type mockIntegVoiceServer struct {
	wsURL   string
	opusCh  chan []byte
	identCh chan voice.IdentifyData
	closeFn func()
}

func startMockIntegVoiceServer(t *testing.T, ssrc uint32) *mockIntegVoiceServer {
	t.Helper()

	udpSrv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	srvCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatal(err)
	}

	opusCh := make(chan []byte, 8)
	identCh := make(chan voice.IdentifyData, 8)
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
					case opusCh <- opened.Payload:
					default:
					}
				}
			}
		}
	}()

	udpPort := udpSrv.LocalAddr().(*net.UDPAddr).Port
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  ssrc,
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
						SecretKey: voice.SecretKey(secretKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			}
		}
	}))

	s := &mockIntegVoiceServer{
		wsURL:   "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		opusCh:  opusCh,
		identCh: identCh,
		closeFn: func() {
			wsSrv.Close()
			_ = udpSrv.Close()
		},
	}
	t.Cleanup(s.closeFn)
	return s
}

func TestClientVoiceLifecycleMigrationMoveAndDisconnect(t *testing.T) {
	voice1 := startMockIntegVoiceServer(t, 4444)
	voice2 := startMockIntegVoiceServer(t, 5555)

	const guildID snowflake.ID = 8801
	const channel1 snowflake.ID = 8802
	const channel2 snowflake.ID = 8803

	gwSendCh := make(chan any, 32)
	var seq atomic.Int64
	var mainSrv *httptest.Server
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
			gwSendCh <- map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 2500}}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()

			go func() {
				defer cancel()
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						return
					}
					var env struct {
						Op types.GatewayOpcode `json:"op"`
					}
					_ = jsonv2.Unmarshal(raw, &env)
					switch env.Op {
					case types.GatewayOpHeartbeat:
						gwSendCh <- map[string]any{"op": 11}
					case types.GatewayOpIdentify:
						s := seq.Add(1)
						gwSendCh <- map[string]any{
							"op": 0, "t": "READY", "s": s,
							"d": map[string]any{
								"v": 10, "guilds": []any{}, "session_id": "s1",
								"resume_gateway_url": "ws://" + r.Host + "/gateway",
								"user":               map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
							},
						}
					case types.GatewayOpVoiceStateUpdate:
						s1 := seq.Add(1)
						gwSendCh <- map[string]any{
							"op": 0, "t": "VOICE_STATE_UPDATE", "s": s1,
							"d": map[string]any{
								"guild_id": guildID.String(), "channel_id": channel1.String(),
								"user_id": "1001", "session_id": "v_sess_1",
							},
						}
						s2 := seq.Add(1)
						gwSendCh <- map[string]any{
							"op": 0, "t": "VOICE_SERVER_UPDATE", "s": s2,
							"d": map[string]any{
								"token": "v_tok_1", "guild_id": guildID.String(), "endpoint": voice1.wsURL,
							},
						}
					}
				}
			}()

			for {
				select {
				case p := <-gwSendCh:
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

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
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

	// 1. Initial join on voice1.
	vc, err := client.JoinVoice(ctx, guildID, channel1)
	if err != nil {
		t.Fatalf("JoinVoice: %v", err)
	}
	<-voice1.identCh
	if err := vc.SendOpus([]byte("before-move")); err != nil {
		t.Fatalf("SendOpus(voice1): %v", err)
	}
	select {
	case got := <-voice1.opusCh:
		if string(got) != "before-move" {
			t.Fatalf("voice1 opus = %q", got)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for voice1 opus")
	}

	// 2. Server migration: fake gateway sends second VOICE_SERVER_UPDATE pointing to voice2.
	gwSendCh <- map[string]any{
		"op": 0, "t": "VOICE_SERVER_UPDATE", "s": seq.Add(1),
		"d": map[string]any{
			"token": "v_tok_2", "guild_id": guildID.String(), "endpoint": voice2.wsURL,
		},
	}
	select {
	case id := <-voice2.identCh:
		if id.Token != "v_tok_2" || id.SessionID != "v_sess_1" {
			t.Fatalf("voice2 Identify = %+v", id)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for voice2 Identify on server migration")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if vc.SendOpus([]byte("after-migrate")) == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	select {
	case got := <-voice2.opusCh:
		if string(got) != "after-migrate" {
			t.Fatalf("voice2 opus = %q", got)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for voice2 opus")
	}

	// 3. Moderator move / session update: VOICE_STATE_UPDATE moves bot to channel2 with v_sess_2.
	gwSendCh <- map[string]any{
		"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
		"d": map[string]any{
			"guild_id": guildID.String(), "channel_id": channel2.String(),
			"user_id": "1001", "session_id": "v_sess_2",
		},
	}
	select {
	case id := <-voice2.identCh:
		if id.SessionID != "v_sess_2" {
			t.Fatalf("voice2 Identify session = %q, want v_sess_2", id.SessionID)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for voice2 Identify after channel move")
	}
	if vc.ChannelID() != channel2 || vc.SessionID() != "v_sess_2" {
		t.Fatalf("vc state after move = (ch=%d, sess=%q)", vc.ChannelID(), vc.SessionID())
	}

	// 4. Bot kicked/disconnected from voice (channel_id: null) closes connection & removes it.
	gwSendCh <- map[string]any{
		"op": 0, "t": "VOICE_STATE_UPDATE", "s": seq.Add(1),
		"d": map[string]any{
			"guild_id": guildID.String(), "channel_id": nil,
			"user_id": "1001", "session_id": "v_sess_2",
		},
	}
	select {
	case <-vc.Done():
	case <-ctx.Done():
		t.Fatal("timeout waiting for vc.Done() on channel_id: null")
	}
	if _, ok := client.VoiceConnection(guildID); ok {
		t.Fatal("expected VoiceConnection cleared after channel_id: null")
	}

	if err := client.Close(context.Background()); err != nil {
		t.Fatalf("client.Close: %v", err)
	}
	assertNoLibraryGoroutineLeaks(t)
}

func signDiscordHTTP(req *http.Request, priv ed25519.PrivateKey, ts string, body []byte) {
	msg := make([]byte, len(ts)+len(body))
	copy(msg, ts)
	copy(msg[len(ts):], body)
	sig := ed25519.Sign(priv, msg)
	req.Header.Set(router.HeaderTimestamp, ts)
	req.Header.Set(router.HeaderSignature, hex.EncodeToString(sig))
}

func TestRouterGatewayCommandsComponentsModalsAndAwaitCoexistence(t *testing.T) {
	t.Parallel()

	srv := newMockGatewayREST(t)

	var (
		mu             sync.Mutex
		callbackBodies []types.InteractionCallbackResponse
		globalSyncCmds []types.ApplicationCommandData
		guildSyncCmds  []types.ApplicationCommandData
	)

	srv.onREST = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v10/interactions/") && strings.HasSuffix(r.URL.Path, "/callback"):
			var cb types.InteractionCallbackResponse
			if err := jsonv2.Unmarshal(body, &cb); err == nil {
				mu.Lock()
				callbackBodies = append(callbackBodies, cb)
				mu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
			return true

		case r.Method == http.MethodPost && r.URL.Path == "/api/v10/channels/3001/messages":
			w.Header().Set("Content-Type", "application/json")
			_ = jsonv2.MarshalWrite(w, map[string]any{
				"id":         "5050",
				"channel_id": "3001",
				"content":    "pick",
				"timestamp":  time.Now().UTC().Format(time.RFC3339),
				"author":     map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
			})
			return true

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/applications/1001/commands":
			var cmds []types.ApplicationCommandData
			if err := jsonv2.Unmarshal(body, &cmds); err == nil {
				mu.Lock()
				globalSyncCmds = cmds
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return true

		case r.Method == http.MethodPut && r.URL.Path == "/api/v10/applications/1001/guilds/7001/commands":
			var cmds []types.ApplicationCommandData
			if err := jsonv2.Unmarshal(body, &cmds); err == nil {
				mu.Lock()
				guildSyncCmds = cmds
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return true
		}
		return false
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot fake-token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	r := client.Router()

	var traceMu sync.Mutex
	var trace []string
	appendTrace := func(s string) {
		traceMu.Lock()
		trace = append(trace, s)
		traceMu.Unlock()
	}

	errCh := make(chan error, 4)
	r.Use(discord.RecoverMiddleware(slog.New(slog.DiscardHandler)), func(next discord.HandlerFunc) discord.HandlerFunc {
		return func(c *discord.InteractionContext) error {
			appendTrace("mw1")
			return next(c)
		}
	}, func(next discord.HandlerFunc) discord.HandlerFunc {
		return func(c *discord.InteractionContext) error {
			appendTrace("mw2")
			return next(c)
		}
	})
	r.OnError(func(_ *discord.InteractionContext, err error) {
		errCh <- err
	})

	pingDef := builders.NewSlashCommand("ping", "Latency check")
	adminDef := builders.NewSlashCommand("admin", "Admin tools").AddSubcommandGroup(
		builders.NewSubcommandGroup("roles", "Manage roles").AddSubcommand(
			builders.NewSubcommand("assign", "Assign a role").AddOptions(
				builders.StringOption("reason", "Audit reason").SetAutocomplete(true),
			),
		),
	)
	inspectDef := builders.NewUserContextCommand("Inspect User")

	doneEvents := make(chan string, 8)
	r.MustCommand(pingDef, func(c *discord.InteractionContext) error {
		appendTrace("ping")
		_, err := c.ReplyContent(c.Context(), "pong", false)
		doneEvents <- "ping"
		return err
	})
	if err := r.RegisterDefinitions(adminDef, inspectDef); err != nil {
		t.Fatalf("RegisterDefinitions: %v", err)
	}
	r.SubcommandGroup("admin", "roles", "assign", func(c *discord.InteractionContext) error {
		appendTrace("admin.roles.assign")
		_, err := c.ReplyContent(c.Context(), "assigned", true)
		doneEvents <- "subcmd"
		return err
	})
	r.UserCommand("Inspect User", func(c *discord.InteractionContext) error {
		target, _ := c.TargetID()
		_, err := c.ReplyContent(c.Context(), "inspect:"+target.String(), true)
		doneEvents <- "usercmd"
		return err
	})
	r.AutocompleteOption("admin", "reason", func(c *discord.InteractionContext) error {
		_, _, typed, _ := c.Options().Focused()
		err := c.Autocomplete(c.Context(), types.ApplicationCommandOptionChoice{Name: "Match: " + typed, Value: typed})
		doneEvents <- "auto"
		return err
	})
	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		tid, _ := c.Params.Snowflake("id")
		_, err := c.ReplyContent(c.Context(), "closed:"+tid.String(), false)
		doneEvents <- "button"
		return err
	})
	r.MustSelectMenu("role:pick:{guild}", func(c *discord.InteractionContext) error {
		_, err := c.ReplyContent(c.Context(), c.Params.Value("guild")+":"+strings.Join(c.Values(), ","), true)
		doneEvents <- "select"
		return err
	})
	r.MustModal("feedback:{kind}", func(c *discord.InteractionContext) error {
		msg, _ := c.ModalValue("details")
		_, err := c.ReplyContent(c.Context(), c.Params.Value("kind")+":"+msg, true)
		doneEvents <- "modal"
		return err
	})
	r.Slash("panic_cmd", func(_ *discord.InteractionContext) error {
		panic("kaput")
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// Verify SyncGlobal & SyncGuild push definitions cleanly.
	if synced, err := r.SyncGlobal(ctx, 1001); err != nil || len(synced) != 3 {
		t.Fatalf("SyncGlobal = (%d, %v), want 3 definitions", len(synced), err)
	}
	if synced, err := r.SyncGuild(ctx, 1001, 7001); err != nil || len(synced) != 3 {
		t.Fatalf("SyncGuild = (%d, %v), want 3 definitions", len(synced), err)
	}
	mu.Lock()
	if len(globalSyncCmds) != 3 || len(guildSyncCmds) != 3 {
		t.Fatalf("synced command counts global=%d guild=%d", len(globalSyncCmds), len(guildSyncCmds))
	}
	mu.Unlock()

	// Dispatch interactions over Gateway stream.
	srv.broadcastDispatch(2, "INTERACTION_CREATE", map[string]any{
		"id": "101", "application_id": "1001", "type": 2, "token": "t1", "version": 1,
		"data": map[string]any{"name": "ping", "type": 1},
	})
	srv.broadcastDispatch(3, "INTERACTION_CREATE", map[string]any{
		"id": "102", "application_id": "1001", "type": 2, "token": "t2", "version": 1,
		"data": map[string]any{
			"name": "admin", "type": 1,
			"options": []any{map[string]any{
				"name": "roles", "type": 2,
				"options": []any{map[string]any{"name": "assign", "type": 1}},
			}},
		},
	})
	srv.broadcastDispatch(4, "INTERACTION_CREATE", map[string]any{
		"id": "103", "application_id": "1001", "type": 2, "token": "t3", "version": 1,
		"data": map[string]any{"name": "Inspect User", "type": 2, "target_id": "8888"},
	})
	srv.broadcastDispatch(5, "INTERACTION_CREATE", map[string]any{
		"id": "104", "application_id": "1001", "type": 4, "token": "t4", "version": 1,
		"data": map[string]any{
			"name":    "admin",
			"options": []any{map[string]any{"name": "reason", "type": 3, "value": "typo", "focused": true}},
		},
	})
	srv.broadcastDispatch(6, "INTERACTION_CREATE", map[string]any{
		"id": "105", "application_id": "1001", "type": 3, "token": "t5", "version": 1,
		"data": map[string]any{"custom_id": "ticket:close:777", "component_type": 2},
	})
	srv.broadcastDispatch(7, "INTERACTION_CREATE", map[string]any{
		"id": "106", "application_id": "1001", "type": 3, "token": "t6", "version": 1,
		"data": map[string]any{"custom_id": "role:pick:7001", "component_type": 3, "values": []string{"mod", "dev"}},
	})
	srv.broadcastDispatch(8, "INTERACTION_CREATE", map[string]any{
		"id": "107", "application_id": "1001", "type": 5, "token": "t7", "version": 1,
		"data": map[string]any{
			"custom_id": "feedback:bug",
			"components": []any{map[string]any{
				"type":  18,
				"label": "Details",
				"component": map[string]any{
					"type": 4, "custom_id": "details", "style": 2, "value": "crashed",
				},
			}},
		},
	})
	srv.broadcastDispatch(9, "INTERACTION_CREATE", map[string]any{
		"id": "108", "application_id": "1001", "type": 2, "token": "t8", "version": 1,
		"data": map[string]any{"name": "panic_cmd", "type": 1},
	})

	expectedDone := map[string]bool{"ping": false, "subcmd": false, "usercmd": false, "auto": false, "button": false, "select": false, "modal": false}
	for range len(expectedDone) {
		select {
		case tag := <-doneEvents:
			expectedDone[tag] = true
		case <-ctx.Done():
			t.Fatalf("timed out waiting for routed interactions, got %+v", expectedDone)
		}
	}

	// RecoverMiddleware must forward panic as error into OnError without crashing.
	select {
	case rerr := <-errCh:
		if rerr == nil || !strings.Contains(rerr.Error(), "panic recovered: kaput") {
			t.Fatalf("recovered error = %v", rerr)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for panic OnError")
	}

	// Verify coexistence with Message.CollectComponents for unrouted custom_ids.
	msg, err := client.Messages.SendContent(ctx, 3001, "pick")
	if err != nil {
		t.Fatalf("SendContent: %v", err)
	}
	col := msg.CollectComponents(ctx, collectors.Options[*discord.Interaction]{
		Max:     1,
		Timeout: 2 * time.Second,
	})
	srv.broadcastDispatch(10, "INTERACTION_CREATE", map[string]any{
		"id": "109", "application_id": "1001", "type": 3, "token": "t9", "version": 1,
		"message": map[string]any{"id": "5050", "channel_id": "3001"},
		"data":    map[string]any{"custom_id": "adhoc_unrouted_btn", "component_type": 2},
	})
	got, ok := col.Next(ctx)
	if !ok {
		t.Fatalf("CollectComponents failed: endReason=%q", col.EndReason())
	}
	if got.CustomID() != "adhoc_unrouted_btn" {
		t.Fatalf("CollectComponents CustomID = %q", got.CustomID())
	}
	select {
	case err := <-errCh:
		t.Fatalf("unexpected router error during coexistence: %v", err)
	default:
	}

	traceMu.Lock()
	hasPingOrder := false
	for i := 0; i+2 < len(trace); i++ {
		if trace[i] == "mw1" && trace[i+1] == "mw2" && trace[i+2] == "ping" {
			hasPingOrder = true
			break
		}
	}
	if !hasPingOrder {
		t.Fatalf("expected [mw1 mw2 ping] middleware sequence in trace, got %v", trace)
	}
	traceMu.Unlock()

	mu.Lock()
	defer mu.Unlock()
	var contents []string
	for _, cb := range callbackBodies {
		if cb.Data != nil {
			if c, ok := cb.Data.Content.Unwrap(); ok {
				contents = append(contents, c)
			}
		}
	}
	for _, want := range []string{"pong", "assigned", "inspect:8888", "closed:777", "7001:mod,dev", "bug:crashed"} {
		if !slices.Contains(contents, want) {
			t.Fatalf("missing response content %q in %v", want, contents)
		}
	}
}

func TestClientWebhookHandlerEndToEnd(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubHex := hex.EncodeToString(pub)

	var (
		mu             sync.Mutex
		restCalls      int
		restCallbackCB types.InteractionCallbackResponse
	)
	restSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		restCalls++
		_ = jsonv2.Unmarshal(body, &restCallbackCB)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = jsonv2.MarshalWrite(w, map[string]any{
			"resource": map[string]any{
				"message": map[string]any{
					"id":         "9501",
					"channel_id": "3001",
					"content":    "stored-via-rest",
					"timestamp":  time.Now().UTC().Format(time.RFC3339),
					"author":     map[string]any{"id": "1001", "username": "bot", "discriminator": "0", "bot": true},
				},
			},
		})
	}))
	defer restSrv.Close()

	// Empty token proves HTTP Webhook mode works without opening Gateway WS.
	client, err := discord.New("", discord.WithRESTOptions(rest.WithBaseURL(restSrv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New: %v", err)
	}

	r := client.Router()
	r.Slash("greet", func(c *discord.InteractionContext) error {
		name := "stranger"
		if c.User() != nil {
			name = c.User().Username()
		}
		_, err := c.ReplyContent(c.Context(), "Hello, "+name+"!", false)
		return err
	})
	r.MustButton("ticket:close:{id}", func(c *discord.InteractionContext) error {
		id, _ := c.Params.Snowflake("id")
		_, err := c.Update(c.Context(), discord.ReplyOptions{
			Content: option.Some("Ticket closed: " + id.String()),
		})
		return err
	})

	withRespMsgCh := make(chan *discord.Message, 1)
	r.Slash("withresp", func(c *discord.InteractionContext) error {
		msg, err := c.Reply(c.Context(), discord.ReplyOptions{
			Content:      option.Some("stored-via-rest"),
			WithResponse: true,
		})
		if err != nil {
			return err
		}
		withRespMsgCh <- msg
		return nil
	})

	wh, err := client.WebhookHandler(pubHex)
	if err != nil {
		t.Fatalf("WebhookHandler: %v", err)
	}
	httpSrv := httptest.NewServer(wh)
	defer httpSrv.Close()

	postSigned := func(payload string, tamperSig bool) (*http.Response, []byte) {
		body := []byte(payload)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL, bytes.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		nowTS := time.Now().Unix()
		signDiscordHTTP(req, priv, strconv.FormatInt(nowTS, 10), body)
		if tamperSig {
			req.Header.Set(router.HeaderTimestamp, strconv.FormatInt(nowTS+1, 10))
		}
		resp, err := httpSrv.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(resp.Body)
		return resp, respBody
	}

	// 1. Tampered signature -> 401.
	respBad, _ := postSigned(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`, true)
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tampered status = %d, want 401", respBad.StatusCode)
	}

	// 2. PING -> 200 {"type":1}.
	respPing, pingBody := postSigned(`{"id":"1","application_id":"2","type":1,"token":"t","version":1}`, false)
	if respPing.StatusCode != http.StatusOK || strings.TrimSpace(string(pingBody)) != `{"type":1}` {
		t.Fatalf("PING = (%d, %q)", respPing.StatusCode, string(pingBody))
	}

	// 3. Slash command -> synchronous 200 JSON without REST call.
	respGreet, greetBody := postSigned(`{"id":"2","application_id":"1001","type":2,"token":"t2","version":1,"user":{"id":"42","username":"Alice","discriminator":"0"},"data":{"name":"greet","type":1}}`, false)
	if respGreet.StatusCode != http.StatusOK {
		t.Fatalf("greet status = %d, body = %s", respGreet.StatusCode, greetBody)
	}
	var greetCB types.InteractionCallbackResponse
	if err := jsonv2.Unmarshal(greetBody, &greetCB); err != nil {
		t.Fatalf("unmarshal greet cb: %v", err)
	}
	if greetCB.Type != types.InteractionCallbackChannelMessageWithSource || greetCB.Data.Content.ValueOr("") != "Hello, Alice!" {
		t.Fatalf("greetCB = %+v", greetCB)
	}
	mu.Lock()
	if restCalls != 0 {
		t.Fatalf("expected 0 REST calls for direct webhook reply, got %d", restCalls)
	}
	mu.Unlock()

	// 4. Parametric button -> synchronous 200 UpdateMessage (type 7).
	respBtn, btnBody := postSigned(`{"id":"3","application_id":"1001","type":3,"token":"t3","version":1,"data":{"custom_id":"ticket:close:123456789012345678","component_type":2}}`, false)
	if respBtn.StatusCode != http.StatusOK {
		t.Fatalf("button status = %d", respBtn.StatusCode)
	}
	var btnCB types.InteractionCallbackResponse
	if err := jsonv2.Unmarshal(btnBody, &btnCB); err != nil {
		t.Fatalf("unmarshal button cb: %v", err)
	}
	if btnCB.Type != types.InteractionCallbackUpdateMessage || btnCB.Data.Content.ValueOr("") != "Ticket closed: 123456789012345678" {
		t.Fatalf("btnCB = %+v", btnCB)
	}

	// 5. WithResponse=true delegates via REST callback and returns 202 Accepted on webhook HTTP response.
	respWith, _ := postSigned(`{"id":"4","application_id":"1001","type":2,"token":"t4","version":1,"data":{"name":"withresp","type":1}}`, false)
	if respWith.StatusCode != http.StatusAccepted {
		t.Fatalf("withresp status = %d, want 202", respWith.StatusCode)
	}
	msg := <-withRespMsgCh
	if msg == nil || msg.ID() != 9501 || msg.Content() != "stored-via-rest" {
		t.Fatalf("withResp msg = %+v", msg)
	}
	if cached, ok := client.Messages.Cache(3001, 9501); !ok || cached.Content() != "stored-via-rest" {
		t.Fatalf("expected with_response message to be cached, got (%+v, %v)", cached, ok)
	}
	mu.Lock()
	if restCalls != 1 || restCallbackCB.Data.Content.ValueOr("") != "stored-via-rest" {
		t.Fatalf("REST fallback = calls:%d cb:%+v", restCalls, restCallbackCB)
	}
	mu.Unlock()
}

var (
	benchGuildMembers   discord.GuildMemberManager
	benchGuildRoles     discord.GuildRoleManager
	benchGuildChannels  discord.GuildChannelManager
	benchGuildThreads   discord.GuildThreadManager
	benchGuildBans      discord.GuildBanManager
	benchGuildEmojis    discord.GuildEmojiManager
	benchGuildStickers  discord.GuildStickerManager
	benchGuildWebhooks  discord.GuildWebhookManager
	benchGuildInvites   discord.GuildInviteManager
	benchGuildAutoMod   discord.GuildAutoModManager
	benchGuildEvents    discord.GuildScheduledEventManager
	benchGuildSound     discord.GuildSoundboardManager
	benchGuildAudit     discord.GuildAuditLogManager
	benchMemberRoles    discord.MemberRoleManager
	benchChanMessages   discord.ChannelMessageManager
	benchChanThreads    discord.ChannelThreadManager
	benchChanOverwrites discord.ChannelOverwriteManager
	benchChanPins       discord.ChannelPinManager
	benchChanWebhooks   discord.ChannelWebhookManager
	benchChanInvites    discord.ChannelInviteManager
	benchMsgReactions   discord.MessageReactionManager
)

func TestValueSubManagersZeroAlloc(t *testing.T) {
	c, err := discord.New("Bot test")
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}
	g := &discord.Guild{Client: c, Data: types.GuildData{ID: 100}}
	m := &discord.Member{Client: c, Data: types.MemberData{GuildID: 100, User: &types.UserData{ID: 200}}}
	ch := &discord.Channel{Client: c, Data: types.ChannelData{ID: 300, GuildID: option.Some(snowflake.ID(100))}}
	msg := &discord.Message{Client: c, Data: types.MessageData{ID: 400, ChannelID: 300}}

	allocs := testing.AllocsPerRun(100, func() {
		benchGuildMembers = g.Members()
		benchGuildRoles = g.Roles()
		benchGuildChannels = g.Channels()
		benchGuildThreads = g.Threads()
		benchGuildBans = g.Bans()
		benchGuildEmojis = g.Emojis()
		benchGuildStickers = g.Stickers()
		benchGuildWebhooks = g.Webhooks()
		benchGuildInvites = g.Invites()
		benchGuildAutoMod = g.AutoMod()
		benchGuildEvents = g.ScheduledEvents()
		benchGuildSound = g.Soundboard()
		benchGuildAudit = g.AuditLogs()
		benchMemberRoles = m.Roles()
		benchChanMessages = ch.Messages()
		benchChanThreads = ch.Threads()
		benchChanOverwrites = ch.Overwrites()
		benchChanPins = ch.Pins()
		benchChanWebhooks = ch.Webhooks()
		benchChanInvites = ch.Invites()
		benchMsgReactions = msg.Reactions()
	})
	if allocs != 0 {
		t.Fatalf("value sub-manager constructors allocated: %v allocs/run, want 0", allocs)
	}
}

func BenchmarkValueSubManagersZeroAlloc(b *testing.B) {
	c, err := discord.New("Bot bench")
	if err != nil {
		b.Fatalf("discord.New error: %v", err)
	}
	g := &discord.Guild{Client: c, Data: types.GuildData{ID: 100}}
	m := &discord.Member{Client: c, Data: types.MemberData{GuildID: 100, User: &types.UserData{ID: 200}}}
	ch := &discord.Channel{Client: c, Data: types.ChannelData{ID: 300, GuildID: option.Some(snowflake.ID(100))}}
	msg := &discord.Message{Client: c, Data: types.MessageData{ID: 400, ChannelID: 300}}

	b.ReportAllocs()
	for b.Loop() {
		benchGuildMembers = g.Members()
		benchGuildRoles = g.Roles()
		benchGuildChannels = g.Channels()
		benchGuildThreads = g.Threads()
		benchGuildBans = g.Bans()
		benchGuildEmojis = g.Emojis()
		benchGuildStickers = g.Stickers()
		benchGuildWebhooks = g.Webhooks()
		benchGuildInvites = g.Invites()
		benchGuildAutoMod = g.AutoMod()
		benchGuildEvents = g.ScheduledEvents()
		benchGuildSound = g.Soundboard()
		benchGuildAudit = g.AuditLogs()
		benchMemberRoles = m.Roles()
		benchChanMessages = ch.Messages()
		benchChanThreads = ch.Threads()
		benchChanOverwrites = ch.Overwrites()
		benchChanPins = ch.Pins()
		benchChanWebhooks = ch.Webhooks()
		benchChanInvites = ch.Invites()
		benchMsgReactions = msg.Reactions()
	}
}

func TestSnapshotVsLiveCacheAndRefresh(t *testing.T) {
	ctx := context.Background()
	const (
		guildID   snowflake.ID = 100
		channelID snowflake.ID = 200
		userID    snowflake.ID = 300
		msgID     snowflake.ID = 400
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v10")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && path == "/users/300":
			_ = jsonv2.MarshalWrite(w, types.UserData{ID: userID, Username: "alice_rest"})
		case r.Method == http.MethodGet && path == "/guilds/100":
			_ = jsonv2.MarshalWrite(w, types.GuildData{ID: guildID, Name: "Guild REST"})
		case r.Method == http.MethodGet && path == "/guilds/100/members/300":
			_ = jsonv2.MarshalWrite(w, types.MemberData{
				User:     &types.UserData{ID: userID, Username: "alice_rest"},
				Nick:     option.Value("REST Nick"),
				JoinedAt: time.Unix(1700000000, 0).UTC(),
			})
		case r.Method == http.MethodGet && path == "/channels/200":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{
				ID:      channelID,
				Type:    types.ChannelTypeGuildText,
				GuildID: option.Some(guildID),
				Name:    option.Value("rest-channel"),
			})
		case r.Method == http.MethodGet && path == "/channels/200/messages/400":
			_ = jsonv2.MarshalWrite(w, types.MessageData{
				ID:        msgID,
				ChannelID: channelID,
				Content:   "message rest",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := discord.New("Bot test", discord.WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}

	// Seed v1 into cache and take snapshots.
	_ = c.State.Users.Set(ctx, userID, types.UserData{ID: userID, Username: "alice_v1"})
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{ID: guildID, Name: "Guild V1"})
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.MemberData{
		GuildID:  guildID,
		User:     &types.UserData{ID: userID, Username: "alice_v1"},
		Nick:     option.Value("V1 Nick"),
		JoinedAt: time.Unix(1700000000, 0).UTC(),
	})
	_ = c.State.Channels.Set(ctx, channelID, types.ChannelData{
		ID:      channelID,
		Type:    types.ChannelTypeGuildText,
		GuildID: option.Some(guildID),
		Name:    option.Value("v1-channel"),
	})
	_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: channelID, EntityID: msgID}, types.MessageData{
		ID:        msgID,
		ChannelID: channelID,
		Content:   "message v1",
	})

	uSnap, _ := c.Users.Cache(userID)
	gSnap, _ := c.Guilds.Cache(guildID)
	mSnap, _ := gSnap.Members().Cache(userID)
	chSnap, _ := gSnap.Channels().Cache(channelID)
	msgSnap, _ := chSnap.Messages().Cache(msgID)

	// Mutate underlying StateCache -> snapshots remain v1, Latest() observes v2.
	_ = c.State.Users.Set(ctx, userID, types.UserData{ID: userID, Username: "alice_v2"})
	_ = c.State.Guilds.Set(ctx, guildID, types.GuildData{ID: guildID, Name: "Guild V2"})
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.MemberData{
		GuildID:  guildID,
		User:     &types.UserData{ID: userID, Username: "alice_v2"},
		Nick:     option.Value("V2 Nick"),
		JoinedAt: time.Unix(1700000000, 0).UTC(),
	})
	_ = c.State.Channels.Set(ctx, channelID, types.ChannelData{
		ID:      channelID,
		Type:    types.ChannelTypeGuildText,
		GuildID: option.Some(guildID),
		Name:    option.Value("v2-channel"),
	})
	_ = c.State.Messages.Set(ctx, cache.CompositeKey{ScopeID: channelID, EntityID: msgID}, types.MessageData{
		ID:        msgID,
		ChannelID: channelID,
		Content:   "message v2",
	})

	if uSnap.Username() != "alice_v1" || gSnap.Name() != "Guild V1" || mSnap.DisplayName() != "V1 Nick" || chSnap.Name() != "v1-channel" || msgSnap.Content() != "message v1" {
		t.Fatal("snapshot mutated after cache update")
	}

	uLive, ok := uSnap.Latest()
	if !ok || uLive.Username() != "alice_v2" {
		t.Fatalf("User.Latest = %v (%v), want alice_v2", uLive, ok)
	}
	gLive, ok := gSnap.Latest()
	if !ok || gLive.Name() != "Guild V2" {
		t.Fatalf("Guild.Latest = %v (%v), want Guild V2", gLive, ok)
	}
	mLive, ok := mSnap.Latest()
	if !ok || mLive.DisplayName() != "V2 Nick" {
		t.Fatalf("Member.Latest = %v (%v), want V2 Nick", mLive, ok)
	}
	chLive, ok := chSnap.Latest()
	if !ok || chLive.Name() != "v2-channel" {
		t.Fatalf("Channel.Latest = %v (%v), want v2-channel", chLive, ok)
	}
	msgLive, ok := msgSnap.Latest()
	if !ok || msgLive.Content() != "message v2" {
		t.Fatalf("Message.Latest = %v (%v), want message v2", msgLive, ok)
	}

	// Fetch pulls REST state and updates cache too.
	if uRef, err := uSnap.Fetch(ctx); err != nil || uRef.Username() != "alice_rest" {
		t.Fatalf("User.Fetch = (%v, %v)", uRef, err)
	}
	if gRef, err := gSnap.Fetch(ctx); err != nil || gRef.Name() != "Guild REST" {
		t.Fatalf("Guild.Fetch = (%v, %v)", gRef, err)
	}
	if mRef, err := mSnap.Fetch(ctx); err != nil || mRef.DisplayName() != "REST Nick" {
		t.Fatalf("Member.Fetch = (%v, %v)", mRef, err)
	}
	if chRef, err := chSnap.Fetch(ctx); err != nil || chRef.Name() != "rest-channel" {
		t.Fatalf("Channel.Fetch = (%v, %v)", chRef, err)
	}
	if msgRef, err := msgSnap.Fetch(ctx); err != nil || msgRef.Content() != "message rest" {
		t.Fatalf("Message.Fetch = (%v, %v)", msgRef, err)
	}
}

func TestSubManagersCRUDPaginatorsAndEntityActions(t *testing.T) {
	ctx := context.Background()
	const (
		guildID   snowflake.ID = 100
		channelID snowflake.ID = 200
		threadID  snowflake.ID = 250
		userID    snowflake.ID = 300
		roleID    snowflake.ID = 400
		msgID     snowflake.ID = 500
		emojiID   snowflake.ID = 600
		ruleID    snowflake.ID = 700
		eventID   snowflake.ID = 800
		soundID   snowflake.ID = 900
	)

	var (
		mu   sync.Mutex
		hits []string
	)
	record := func(r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v10"))
		mu.Unlock()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(r)
		path := strings.TrimPrefix(r.URL.Path, "/api/v10")
		w.Header().Set("Content-Type", "application/json")
		key := r.Method + " " + path

		switch key {
		case "PATCH /guilds/100":
			_ = jsonv2.MarshalWrite(w, types.GuildData{ID: guildID, Name: "Edited Guild"})
		case "GET /guilds/100/members":
			after := r.URL.Query().Get("after")
			if after == "" || after == "0" {
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 1, Username: "m1"}},
					{User: &types.UserData{ID: 2, Username: "m2"}},
				})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.MemberData{
					{User: &types.UserData{ID: 3, Username: "m3"}},
				})
			}
		case "GET /guilds/100/members/search":
			_ = jsonv2.MarshalWrite(w, []types.MemberData{{User: &types.UserData{ID: userID, Username: "alice"}}})
		case "PATCH /guilds/100/members/300":
			_ = jsonv2.MarshalWrite(w, types.MemberData{User: &types.UserData{ID: userID, Username: "alice"}, Nick: option.Value("NewNick")})
		case "DELETE /guilds/100/members/300":
			w.WriteHeader(http.StatusNoContent)
		case "PUT /guilds/100/members/300/roles/400", "DELETE /guilds/100/members/300/roles/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/roles":
			_ = jsonv2.MarshalWrite(w, types.RoleData{ID: roleID, Name: "Mod", Color: 0, Permissions: bitfield.PermissionManageMessages})
		case "PATCH /guilds/100/roles/400":
			_ = jsonv2.MarshalWrite(w, types.RoleData{ID: roleID, Name: "Admin"})
		case "DELETE /guilds/100/roles/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/channels":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: channelID, Type: types.ChannelTypeGuildText, GuildID: option.Some(guildID), Name: option.Value("general")})
		case "GET /guilds/100/threads/active":
			_ = jsonv2.MarshalWrite(w, types.ActiveThreadsResponseData{
				Threads: []types.ChannelData{{ID: threadID, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID), Name: option.Value("t1")}},
			})
		case "POST /guilds/100/emojis":
			_ = jsonv2.MarshalWrite(w, types.EmojiData{ID: option.Value(emojiID), Name: option.Value("party")})
		case "DELETE /guilds/100/emojis/600":
			w.WriteHeader(http.StatusNoContent)
		case "POST /guilds/100/auto-moderation/rules":
			_ = jsonv2.MarshalWrite(w, types.AutoModRuleData{ID: ruleID, GuildID: guildID, Name: "NoSpam"})
		case "POST /guilds/100/scheduled-events":
			_ = jsonv2.MarshalWrite(w, types.GuildScheduledEventData{ID: eventID, GuildID: guildID, Name: "TownHall"})
		case "POST /guilds/100/soundboard-sounds":
			_ = jsonv2.MarshalWrite(w, types.SoundboardSoundData{SoundID: soundID, Name: "horn", Volume: 1.0})
		case "POST /channels/200/send-soundboard-sound":
			w.WriteHeader(http.StatusNoContent)
		case "GET /channels/200/messages":
			before := r.URL.Query().Get("before")
			if before == "" || before == "0" {
				_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: 12, ChannelID: channelID, Content: "p1"}, {ID: 11, ChannelID: channelID, Content: "p2"}})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: 10, ChannelID: channelID, Content: "p3"}})
			}
		case "POST /channels/200/messages":
			_ = jsonv2.MarshalWrite(w, types.MessageData{ID: msgID, ChannelID: channelID, Content: "hello"})
		case "POST /channels/200/messages/bulk-delete", "PUT /channels/200/permissions/400", "DELETE /channels/200/permissions/400":
			w.WriteHeader(http.StatusNoContent)
		case "POST /channels/200/followers":
			_ = jsonv2.MarshalWrite(w, types.FollowedChannelData{ChannelID: channelID, WebhookID: 999})
		case "POST /channels/200/threads":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: threadID, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID)})
		case "POST /channels/200/messages/500/threads":
			_ = jsonv2.MarshalWrite(w, types.ChannelData{ID: threadID + 1, Type: types.ChannelTypePublicThread, GuildID: option.Some(guildID), ParentID: option.Value(channelID)})
		case "PUT /channels/200/pins/500", "DELETE /channels/200/pins/500":
			w.WriteHeader(http.StatusNoContent)
		case "GET /channels/200/pins":
			_ = jsonv2.MarshalWrite(w, []types.MessageData{{ID: msgID, ChannelID: channelID, Pinned: true}})
		case "POST /channels/200/messages/500/crosspost":
			_ = jsonv2.MarshalWrite(w, types.MessageData{ID: msgID, ChannelID: channelID, Content: "crossposted"})
		case "GET /channels/200/messages/500/reactions/👍":
			after := r.URL.Query().Get("after")
			if after == "" || after == "0" {
				_ = jsonv2.MarshalWrite(w, []types.UserData{{ID: 1, Username: "u1"}, {ID: 2, Username: "u2"}})
			} else {
				_ = jsonv2.MarshalWrite(w, []types.UserData{{ID: 3, Username: "u3"}})
			}
		case "PUT /channels/200/messages/500/reactions/👍/@me",
			"DELETE /channels/200/messages/500/reactions/👍/300":
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /guilds/100":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected REST call: %s", key)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := discord.New("Bot test", discord.WithRESTOptions(rest.WithBaseURL(srv.URL+"/api")))
	if err != nil {
		t.Fatalf("discord.New error: %v", err)
	}

	g := &discord.Guild{Client: c, Data: types.GuildData{ID: guildID, OwnerID: 999}}
	_ = c.State.Guilds.Set(ctx, guildID, g.Data)

	// Guild direct actions & Shard()
	editedGuild, err := g.Edit(ctx, rest.ModifyGuildParams{Name: option.Some("Edited Guild")})
	if err != nil || editedGuild.Name() != "Edited Guild" {
		t.Fatalf("Guild.Edit = (%v, %v)", editedGuild, err)
	}
	if sh, ok := g.Shard(); ok || sh != nil {
		t.Fatalf("expected Shard() = (nil, false) before Gateway.Start, got (%v, %v)", sh, ok)
	}
	if g.ShardID() != 0 {
		t.Fatalf("ShardID() = %d, want 0", g.ShardID())
	}

	// Guild Members paginator + GuildID stamping
	var memIDs []snowflake.ID
	for mem, err := range g.Members().Paginate(ctx, rest.ListGuildMembersParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Members.Paginate error: %v", err)
		}
		if mem.GuildID() != guildID {
			t.Fatalf("Paginated member missing GuildID: %v", mem.GuildID())
		}
		memIDs = append(memIDs, mem.UserID())
	}
	if len(memIDs) != 3 {
		t.Fatalf("got %d paginated members, want 3", len(memIDs))
	}

	// Roles builder & cache integration
	createdRole, err := g.Roles().CreateBuilder(ctx, builders.NewRole().SetName("Mod").SetColor(0).SetPermissions(bitfield.PermissionManageMessages))
	if err != nil || createdRole.ID != roleID {
		t.Fatalf("Roles.CreateBuilder = (%v, %v)", createdRole, err)
	}
	if cachedRole, ok := g.Roles().Cache(roleID); !ok || cachedRole.Name != "Mod" {
		t.Fatalf("Roles.Cache = (%v, %v)", cachedRole, ok)
	}

	// Guild Channels & Threads
	createdCh, err := g.Channels().CreateBuilder(ctx, builders.NewChannel("general", types.ChannelTypeGuildText))
	if err != nil || createdCh.ID() != channelID {
		t.Fatalf("Channels.CreateBuilder = (%v, %v)", createdCh, err)
	}
	activeThreads, _, err := g.Threads().FetchActive(ctx)
	if err != nil || len(activeThreads) != 1 || activeThreads[0].ID() != threadID {
		t.Fatalf("Threads.FetchActive = (%v, %v)", activeThreads, err)
	}
	if cachedThreads, err := g.Threads().CacheAll(ctx); err != nil || len(cachedThreads) != 1 {
		t.Fatalf("Threads.CacheAll = (%v, %v)", cachedThreads, err)
	}

	// Guild Emojis, AutoMod, ScheduledEvents, Soundboard
	if emoji, err := g.Emojis().Create(ctx, rest.CreateGuildEmojiParams{Name: "party"}); err != nil || emoji.Name.ValueOr("") != "party" {
		t.Fatalf("Emojis.Create = (%v, %v)", emoji, err)
	}
	if _, ok := g.Emojis().Cache(emojiID); !ok {
		t.Fatal("expected emoji to be cached")
	}
	_ = g.Emojis().Delete(ctx, emojiID)
	if _, ok := g.Emojis().Cache(emojiID); ok {
		t.Fatal("expected deleted emoji to be evicted from cache")
	}

	if rule, err := g.AutoMod().CreateBuilder(ctx, builders.NewAutoModRule("NoSpam", types.AutoModEventMessageSend, types.AutoModTriggerSpam).AddBlockMessageAction("")); err != nil || rule.ID != ruleID {
		t.Fatalf("AutoMod.CreateBuilder = (%v, %v)", rule, err)
	}
	if ev, err := g.ScheduledEvents().CreateBuilder(ctx, builders.NewScheduledEvent("TownHall", types.ScheduledEventEntityVoice, time.Now().Add(time.Hour)).SetChannel(channelID)); err != nil || ev.ID != eventID {
		t.Fatalf("ScheduledEvents.CreateBuilder = (%v, %v)", ev, err)
	}
	if snd, err := g.Soundboard().Create(ctx, rest.CreateSoundboardSoundParams{Name: "horn", Sound: "data:audio/ogg;base64,AAA"}); err != nil || snd.SoundID != soundID {
		t.Fatalf("Soundboard.Create = (%v, %v)", snd, err)
	}
	if err := g.Soundboard().Send(ctx, channelID, rest.SendSoundboardSoundParams{SoundID: soundID}); err != nil {
		t.Fatalf("Soundboard.Send error: %v", err)
	}

	// Member direct actions + Roles() + VoiceState/Presence
	mem := &discord.Member{Client: c, Data: types.MemberData{
		GuildID: guildID,
		User:    &types.UserData{ID: userID, Username: "alice"},
		Roles:   []snowflake.ID{roleID},
	}}
	_ = c.State.Members.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, mem.Data)
	_ = c.State.VoiceStates.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.VoiceStateData{UserID: userID, SessionID: "vs1"})
	_ = c.State.Presences.Set(ctx, cache.CompositeKey{ScopeID: guildID, EntityID: userID}, types.PresenceUpdateData{GuildID: guildID, Status: types.PresenceStatusOnline})

	if vs, ok := mem.VoiceState(); !ok || vs.SessionID != "vs1" {
		t.Fatalf("Member.VoiceState = (%v, %v)", vs, ok)
	}
	if pr, ok := mem.Presence(); !ok || pr.Status != types.PresenceStatusOnline {
		t.Fatalf("Member.Presence = (%v, %v)", pr, ok)
	}
	if roles, err := mem.Roles().Cache(ctx); err != nil || len(roles) != 1 || roles[0].ID != roleID {
		t.Fatalf("Member.Roles.Cache = (%v, %v)", roles, err)
	}
	if updatedMem, err := mem.SetNickname(ctx, "NewNick"); err != nil || updatedMem.DisplayName() != "NewNick" {
		t.Fatalf("Member.SetNickname = (%v, %v)", updatedMem, err)
	}
	if _, err := mem.Timeout(ctx, 5*time.Minute); err != nil {
		t.Fatalf("Member.Timeout error: %v", err)
	}
	if _, err := mem.ClearTimeout(ctx); err != nil {
		t.Fatalf("Member.ClearTimeout error: %v", err)
	}
	if _, err := mem.MoveTo(ctx, channelID); err != nil {
		t.Fatalf("Member.MoveTo error: %v", err)
	}
	if _, err := mem.DisconnectVoice(ctx); err != nil {
		t.Fatalf("Member.DisconnectVoice error: %v", err)
	}

	// Channel Messages / Pins / Overwrites / Threads / Direct actions
	var msgs []*discord.Message
	for pm, err := range createdCh.Messages().Paginate(ctx, rest.GetMessagesParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Messages.Paginate error: %v", err)
		}
		msgs = append(msgs, pm)
	}
	if len(msgs) != 3 {
		t.Fatalf("got %d paginated messages, want 3", len(msgs))
	}
	sent, err := createdCh.Messages().SendContent(ctx, "hello")
	if err != nil || sent.ID() != msgID {
		t.Fatalf("Messages.SendContent = (%v, %v)", sent, err)
	}
	if err := createdCh.Overwrites().Edit(ctx, roleID, rest.EditChannelPermissionsParams{Type: types.OverwriteTypeRole}); err != nil {
		t.Fatalf("Overwrites.Edit error: %v", err)
	}
	if err := sent.Pin(ctx); err != nil {
		t.Fatalf("Message.Pin error: %v", err)
	}
	if pinned, err := createdCh.Pins().Fetch(ctx); err != nil || len(pinned) != 1 || pinned[0].ID() != msgID {
		t.Fatalf("Pins.Fetch = (%v, %v)", pinned, err)
	}
	if xp, err := sent.Crosspost(ctx); err != nil || xp.Content() != "crossposted" {
		t.Fatalf("Message.Crosspost = (%v, %v)", xp, err)
	}
	if th, err := sent.StartThread(ctx, rest.StartThreadParams{Name: "discuss"}); err != nil || !th.IsThread() {
		t.Fatalf("Message.StartThread = (%v, %v)", th, err)
	}
	if err := createdCh.BulkDelete(ctx, []snowflake.ID{1, 2}); err != nil {
		t.Fatalf("Channel.BulkDelete error: %v", err)
	}
	if _, err := createdCh.Follow(ctx, 999); err != nil {
		t.Fatalf("Channel.Follow error: %v", err)
	}

	// Message Reactions paginator + actions
	if err := sent.Reactions().Add(ctx, "👍"); err != nil {
		t.Fatalf("Reactions.Add error: %v", err)
	}
	if err := sent.Reactions().RemoveUser(ctx, "👍", userID); err != nil {
		t.Fatalf("Reactions.RemoveUser error: %v", err)
	}
	var reactUsers []*discord.User
	for u, err := range sent.Reactions().PaginateUsers(ctx, "👍", rest.GetReactionsParams{Limit: 2}) {
		if err != nil {
			t.Fatalf("Reactions.PaginateUsers error: %v", err)
		}
		reactUsers = append(reactUsers, u)
	}
	if len(reactUsers) != 3 {
		t.Fatalf("got %d reaction users, want 3", len(reactUsers))
	}

	// Guild delete clears cache entry
	if err := g.Delete(ctx); err != nil {
		t.Fatalf("Guild.Delete error: %v", err)
	}
	if _, ok := g.Latest(); ok {
		t.Fatal("expected deleted guild to be evicted from cache")
	}

	mu.Lock()
	totalHits := len(hits)
	mu.Unlock()
	if totalHits < 20 {
		t.Fatalf("expected >= 20 mock REST calls, got %d", totalHits)
	}
}

func TestPresenceIdentifyAndLiveOp3Update(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	var (
		mu             sync.Mutex
		identifyFrame  string
		presenceFrames []string
	)
	op3Received := make(chan struct{}, 2)

	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, _ chan<- any) {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case types.GatewayOpIdentify:
			identifyFrame = string(raw)
		case types.GatewayOpPresenceUpdate:
			presenceFrames = append(presenceFrames, string(raw))
			select {
			case op3Received <- struct{}{}:
			default:
			}
		}
	}

	initPresence := builders.NewPresence().
		SetStatus(types.PresenceStatusIdle).
		AddActivities(builders.NewWatchingActivity("Shards")).
		Build()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithPresence(initPresence),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	mu.Lock()
	ident := identifyFrame
	mu.Unlock()
	if !strings.Contains(ident, `"status":"idle"`) || !strings.Contains(ident, `"name":"Shards"`) {
		t.Fatalf("IDENTIFY did not include InitialPresence: %s", ident)
	}

	if err := client.SetActivity(ctx, types.PresenceStatusDND, builders.NewPlayingActivity("Go 1.27").Build()); err != nil {
		t.Fatalf("SetActivity: %v", err)
	}

	select {
	case <-op3Received:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Op 3 presence frame")
	}

	mu.Lock()
	frames := slices.Clone(presenceFrames)
	mu.Unlock()
	if len(frames) == 0 || !strings.Contains(frames[0], `"status":"dnd"`) || !strings.Contains(frames[0], `"name":"Go 1.27"`) {
		t.Fatalf("unexpected Op 3 payload: %v", frames)
	}
}

func TestMemberChunkingOp8ReassemblyAndCancellation(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	var (
		mu          sync.Mutex
		op8Payloads []string
		seqCounter  atomic.Int32
	)
	seqCounter.Store(1)

	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, sendCh chan<- any) {
		if op != types.GatewayOpRequestGuildMembers {
			return
		}
		var env struct {
			D types.RequestGuildMembersData `json:"d"`
		}
		if err := jsonv2.Unmarshal(raw, &env); err != nil {
			t.Errorf("unmarshal Op 8: %v", err)
			return
		}
		mu.Lock()
		op8Payloads = append(op8Payloads, string(raw))
		mu.Unlock()

		nonce := env.D.Nonce.ValueOr("")
		if nonce == "cancel_me" {
			return
		}

		if len(env.D.UserIDs) > 0 {
			sendCh <- map[string]any{
				"op": 0,
				"t":  "GUILD_MEMBERS_CHUNK",
				"s":  seqCounter.Add(1),
				"d": map[string]any{
					"guild_id":    env.D.GuildID.String(),
					"chunk_index": 0,
					"chunk_count": 1,
					"members": []any{
						map[string]any{
							"user":      map[string]any{"id": "501", "username": "alice", "discriminator": "0"},
							"roles":     []string{},
							"joined_at": "2026-01-01T00:00:00Z",
						},
					},
					"not_found": []string{"502"},
					"nonce":     nonce,
				},
			}
			return
		}

		// Intentionally send ChunkIndex 1 before ChunkIndex 0 to verify out-of-order reassembly.
		sendCh <- map[string]any{
			"op": 0,
			"t":  "GUILD_MEMBERS_CHUNK",
			"s":  seqCounter.Add(1),
			"d": map[string]any{
				"guild_id":    env.D.GuildID.String(),
				"chunk_index": 1,
				"chunk_count": 2,
				"members": []any{
					map[string]any{
						"user":      map[string]any{"id": "402", "username": "bob", "discriminator": "0"},
						"roles":     []string{},
						"joined_at": "2026-01-01T00:00:00Z",
					},
				},
				"nonce": nonce,
			},
		}
		sendCh <- map[string]any{
			"op": 0,
			"t":  "GUILD_MEMBERS_CHUNK",
			"s":  seqCounter.Add(1),
			"d": map[string]any{
				"guild_id":    env.D.GuildID.String(),
				"chunk_index": 0,
				"chunk_count": 2,
				"members": []any{
					map[string]any{
						"user":      map[string]any{"id": "401", "username": "carol", "discriminator": "0"},
						"roles":     []string{},
						"joined_at": "2026-01-01T00:00:00Z",
					},
				},
				"presences": []any{
					map[string]any{
						"user":          map[string]any{"id": "401"},
						"guild_id":      env.D.GuildID.String(),
						"status":        "online",
						"activities":    []any{},
						"client_status": map[string]any{"desktop": "online"},
					},
				},
				"nonce": nonce,
			},
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// 1. Multi-chunk query:"" + presences
	res, err := client.RequestGuildMembers(ctx, 9001, discord.MemberChunkRequest{
		Query:     "",
		Limit:     0,
		Presences: true,
	})
	if err != nil {
		t.Fatalf("RequestGuildMembers (all): %v", err)
	}
	if res.ChunksReceived != 2 || len(res.Members) != 2 || len(res.Presences) != 1 {
		t.Fatalf("unexpected chunk result: %+v", res)
	}
	if _, ok, _ := client.State.Members.Get(ctx, cache.CompositeKey{ScopeID: 9001, EntityID: 401}); !ok {
		t.Fatalf("expected member 401 cached in StateCache.Members")
	}
	if _, ok, _ := client.State.Presences.Get(ctx, cache.CompositeKey{ScopeID: 9001, EntityID: 401}); !ok {
		t.Fatalf("expected presence 401 cached in StateCache.Presences")
	}

	// 2. Targeted UserIDs request (must omit query field!)
	resUsers, err := client.RequestGuildMembers(ctx, 9001, discord.MemberChunkRequest{
		UserIDs: []snowflake.ID{501, 502},
	})
	if err != nil {
		t.Fatalf("RequestGuildMembers (user_ids): %v", err)
	}
	if len(resUsers.Members) != 1 || len(resUsers.NotFound) != 1 || resUsers.NotFound[0] != 502 {
		t.Fatalf("unexpected user_ids result: %+v", resUsers)
	}

	mu.Lock()
	payload0 := op8Payloads[0]
	payload1 := op8Payloads[1]
	mu.Unlock()
	if !strings.Contains(payload0, `"query":""`) {
		t.Fatalf("expected explicit empty query in Op 8 payload0: %s", payload0)
	}
	if strings.Contains(payload1, `"query"`) || !strings.Contains(payload1, `"user_ids":["501","502"]`) {
		t.Fatalf("expected user_ids without query in Op 8 payload1: %s", payload1)
	}

	// 3. Cancellation cleanup
	cancelCtx, cancelReq := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancelReq()
	if _, err := client.RequestGuildMembers(cancelCtx, 9001, discord.MemberChunkRequest{Nonce: "cancel_me"}); err == nil {
		t.Fatal("expected deadline error for unfulfilled chunk request")
	}
}

func TestOrderedChannelEventsFIFOAndNonDeadlockingAwaitComponent(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithOrderedChannelEvents(4),
		discord.WithOrderedChannelQueueSize(64),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const count = 20
	var (
		orderMu sync.Mutex
		seenIDs []snowflake.ID
		allDone = make(chan struct{})
	)

	client.OnMessageCreate(func(e *discord.MessageCreateEvent) {
		if e.Content() == "await_trigger" {
			// Verify *Interaction is NOT blocked on the channel worker queue!
			inter, err := e.AwaitComponent(ctx, collectors.Options[*discord.Interaction]{
				Timeout: 2 * time.Second,
				Filter: func(i *discord.Interaction) bool {
					return i.CustomID() == "unblock_btn"
				},
			})
			if err == nil && inter != nil {
				close(allDone)
			}
			return
		}
		time.Sleep(500 * time.Microsecond)
		orderMu.Lock()
		seenIDs = append(seenIDs, e.ID())
		orderMu.Unlock()
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	for i := 1; i <= count; i++ {
		srv.broadcastDispatch(i+1, "MESSAGE_CREATE", map[string]any{
			"id":         fmt.Sprintf("%d", 1000+i),
			"channel_id": "777",
			"guild_id":   "100",
			"content":    "fifo",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
			"author":     map[string]any{"id": "50", "username": "alice", "discriminator": "0"},
		})
	}
	// Enqueue barrier message on the SAME channel that waits for an Interaction!
	srv.broadcastDispatch(count+2, "MESSAGE_CREATE", map[string]any{
		"id":         "9999",
		"channel_id": "777",
		"guild_id":   "100",
		"content":    "await_trigger",
		"timestamp":  time.Now().UTC().Format(time.RFC3339),
		"author":     map[string]any{"id": "50", "username": "alice", "discriminator": "0"},
	})

	// Give the ordered worker just a brief moment to enter AwaitComponent, then broadcast button click.
	time.Sleep(30 * time.Millisecond)
	srv.broadcastDispatch(count+3, "INTERACTION_CREATE", map[string]any{
		"id":             "8888",
		"application_id": "1001",
		"type":           3,
		"channel_id":     "777",
		"guild_id":       "100",
		"token":          "tok",
		"version":        1,
		"message": map[string]any{
			"id":         "9999",
			"channel_id": "777",
			"content":    "await_trigger",
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
		},
		"data": map[string]any{
			"custom_id":      "unblock_btn",
			"component_type": 2,
		},
	})

	select {
	case <-allDone:
	case <-ctx.Done():
		t.Fatal("timeout waiting for AwaitComponent inside ordered channel worker")
	}

	orderMu.Lock()
	defer orderMu.Unlock()
	if len(seenIDs) != count {
		t.Fatalf("expected %d ordered messages, got %d", count, len(seenIDs))
	}
	for i := range count {
		if want := snowflake.ID(1001 + i); seenIDs[i] != want {
			t.Fatalf("out-of-order message at idx %d: got %s, want %s", i, seenIDs[i], want)
		}
	}
}

func TestV10DispatchEventsAndStateCacheSync(t *testing.T) {
	t.Parallel()
	srv := newMockGatewayREST(t)

	op31Seen := make(chan struct{}, 1)
	srv.onGatewayFrame = func(op types.GatewayOpcode, raw []byte, _ chan<- any) {
		if op == types.GatewayOpRequestSoundboardSounds && strings.Contains(string(raw), `"guild_ids":["100"]`) {
			select {
			case op31Seen <- struct{}{}:
			default:
			}
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client, err := discord.New("Bot token",
		discord.WithRESTOptions(rest.WithBaseURL(srv.srv.URL+"/api")),
		discord.WithSyncEvents(true),
		discord.WithInitialJitterFunc(func(time.Duration) time.Duration { return 0 }),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var (
		mu     sync.Mutex
		counts = make(map[string]int)
		inc    = func(k string) {
			mu.Lock()
			counts[k]++
			mu.Unlock()
		}
		doneMarker = make(chan struct{})
	)

	client.OnResumed(func(*discord.ResumedEvent) { inc("RESUMED") })
	client.OnUserUpdate(func(e *discord.UserUpdateEvent) {
		if e.Before != nil && e.Before.Username() == "discordgo_bot" && e.After.Username() == "renamed_bot" {
			inc("USER_UPDATE")
		}
	})
	client.OnRoleCreate(func(*discord.RoleCreateEvent) { inc("GUILD_ROLE_CREATE") })
	client.OnRoleUpdate(func(e *discord.RoleUpdateEvent) {
		if e.Before != nil && e.Before.Name == "Mod" && e.After.Name == "Admin" {
			inc("GUILD_ROLE_UPDATE")
		}
	})
	client.OnRoleDelete(func(e *discord.RoleDeleteEvent) {
		if e.Before != nil && e.Before.Name == "Admin" {
			inc("GUILD_ROLE_DELETE")
		}
	})
	client.OnGuildBanAdd(func(*discord.GuildBanAddEvent) { inc("GUILD_BAN_ADD") })
	client.OnGuildBanRemove(func(*discord.GuildBanRemoveEvent) { inc("GUILD_BAN_REMOVE") })
	client.OnGuildStickersUpdate(func(*discord.GuildStickersUpdateEvent) { inc("GUILD_STICKERS_UPDATE") })
	client.OnThreadListSync(func(*discord.ThreadListSyncEvent) { inc("THREAD_LIST_SYNC") })
	client.OnChannelPinsUpdate(func(*discord.ChannelPinsUpdateEvent) { inc("CHANNEL_PINS_UPDATE") })
	client.OnAutoModRuleCreate(func(*discord.AutoModRuleCreateEvent) { inc("AUTO_MODERATION_RULE_CREATE") })
	client.OnAutoModActionExecution(func(*discord.AutoModActionExecutionEvent) { inc("AUTO_MODERATION_ACTION_EXECUTION") })
	client.OnScheduledEventCreate(func(*discord.ScheduledEventCreateEvent) { inc("GUILD_SCHEDULED_EVENT_CREATE") })
	client.OnScheduledEventUpdate(func(e *discord.ScheduledEventUpdateEvent) {
		if e.Before != nil && e.Before.Name == "Kickoff" && e.After.Name == "Kickoff v2" {
			inc("GUILD_SCHEDULED_EVENT_UPDATE")
		}
	})
	client.OnScheduledEventDelete(func(*discord.ScheduledEventDeleteEvent) { inc("GUILD_SCHEDULED_EVENT_DELETE") })
	client.OnStageInstanceCreate(func(*discord.StageInstanceCreateEvent) { inc("STAGE_INSTANCE_CREATE") })
	client.OnStageInstanceUpdate(func(e *discord.StageInstanceUpdateEvent) {
		if e.Before != nil && e.Before.Topic == "Old Topic" && e.After.Topic == "New Topic" {
			inc("STAGE_INSTANCE_UPDATE")
		}
	})
	client.OnStageInstanceDelete(func(*discord.StageInstanceDeleteEvent) { inc("STAGE_INSTANCE_DELETE") })
	client.OnPresenceUpdate(func(e *discord.PresenceUpdateEvent) {
		inc("PRESENCE_UPDATE:" + string(e.After.Status))
	})
	client.OnSoundboardSoundCreate(func(*discord.SoundboardSoundCreateEvent) { inc("GUILD_SOUNDBOARD_SOUND_CREATE") })
	client.OnSoundboardSounds(func(*discord.SoundboardSoundsEvent) { inc("SOUNDBOARD_SOUNDS") })
	client.OnEntitlementCreate(func(*discord.EntitlementCreateEvent) { inc("ENTITLEMENT_CREATE") })
	client.OnSubscriptionCreate(func(*discord.SubscriptionCreateEvent) { inc("SUBSCRIPTION_CREATE") })
	client.OnPollVoteAdd(func(*discord.PollVoteAddEvent) { inc("MESSAGE_POLL_VOTE_ADD") })
	client.OnInviteCreate(func(*discord.InviteCreateEvent) { inc("INVITE_CREATE") })
	client.OnWebhooksUpdate(func(*discord.WebhooksUpdateEvent) { inc("WEBHOOKS_UPDATE") })
	client.OnTypingStart(func(*discord.TypingStartEvent) { inc("TYPING_START") })
	client.OnVoiceChannelEffectSend(func(*discord.VoiceChannelEffectSendEvent) { inc("VOICE_CHANNEL_EFFECT_SEND") })
	client.OnCommandPermissionsUpdate(func(*discord.CommandPermissionsUpdateEvent) { inc("APPLICATION_COMMAND_PERMISSIONS_UPDATE") })
	client.OnAuditLogEntryCreate(func(*discord.AuditLogEntryCreateEvent) {
		inc("GUILD_AUDIT_LOG_ENTRY_CREATE")
		close(doneMarker)
	})

	if err := client.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close(context.Background()) }()

	// Test Op 31 RequestSoundboardSounds.
	if err := client.Gateway.RequestSoundboardSounds(ctx, []snowflake.ID{100}); err != nil {
		t.Fatalf("RequestSoundboardSounds: %v", err)
	}
	select {
	case <-op31Seen:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Op 31 RequestSoundboardSounds")
	}

	events := []struct {
		typ  string
		data any
	}{
		{"GUILD_CREATE", map[string]any{"id": "100", "name": "TestGuild", "owner_id": "1", "roles": []any{}, "emojis": []any{}, "channels": []any{map[string]any{"id": "200", "type": 0, "name": "general"}}}},
		{"RESUMED", map[string]any{"_trace": []string{"node1"}}},
		{"USER_UPDATE", map[string]any{"id": "1001", "username": "renamed_bot", "discriminator": "0", "bot": true}},
		{"GUILD_ROLE_CREATE", map[string]any{"guild_id": "100", "role": map[string]any{"id": "300", "name": "Mod", "permissions": "0"}}},
		{"GUILD_ROLE_UPDATE", map[string]any{"guild_id": "100", "role": map[string]any{"id": "300", "name": "Admin", "permissions": "8"}}},
		{"GUILD_ROLE_DELETE", map[string]any{"guild_id": "100", "role_id": "300"}},
		{"GUILD_BAN_ADD", map[string]any{"guild_id": "100", "user": map[string]any{"id": "801", "username": "bad", "discriminator": "0"}}},
		{"GUILD_BAN_REMOVE", map[string]any{"guild_id": "100", "user": map[string]any{"id": "801", "username": "bad", "discriminator": "0"}}},
		{"GUILD_STICKERS_UPDATE", map[string]any{"guild_id": "100", "stickers": []any{map[string]any{"id": "901", "name": "wave", "tags": "hi", "type": 2, "format_type": 1}}}},
		{"THREAD_LIST_SYNC", map[string]any{"guild_id": "100", "threads": []any{map[string]any{"id": "205", "type": 11, "name": "synced"}}, "members": []any{}}},
		{"CHANNEL_PINS_UPDATE", map[string]any{"guild_id": "100", "channel_id": "200", "last_pin_timestamp": "2026-07-01T00:00:00Z"}},
		{"AUTO_MODERATION_RULE_CREATE", map[string]any{"id": "701", "guild_id": "100", "name": "Rule1", "creator_id": "1", "event_type": 1, "trigger_type": 1, "trigger_metadata": map[string]any{}, "actions": []any{}, "enabled": true}},
		{"AUTO_MODERATION_ACTION_EXECUTION", map[string]any{"guild_id": "100", "rule_id": "701", "rule_trigger_type": 1, "user_id": "802", "content": "bad", "action": map[string]any{"type": 1}}},
		{"GUILD_SCHEDULED_EVENT_CREATE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 1, "entity_type": 3}},
		{"GUILD_SCHEDULED_EVENT_UPDATE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff v2", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 2, "entity_type": 3}},
		{"GUILD_SCHEDULED_EVENT_DELETE", map[string]any{"id": "601", "guild_id": "100", "name": "Kickoff v2", "scheduled_start_time": "2026-08-01T12:00:00Z", "privacy_level": 2, "status": 4, "entity_type": 3}},
		{"STAGE_INSTANCE_CREATE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "Old Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"STAGE_INSTANCE_UPDATE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "New Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"STAGE_INSTANCE_DELETE", map[string]any{"id": "501", "guild_id": "100", "channel_id": "210", "topic": "New Topic", "privacy_level": 2, "discoverable_disabled": false}},
		{"PRESENCE_UPDATE", map[string]any{"user": map[string]any{"id": "803"}, "guild_id": "100", "status": "online", "activities": []any{}, "client_status": map[string]any{}}},
		{"GUILD_SOUNDBOARD_SOUND_CREATE", map[string]any{"name": "horn", "sound_id": "910", "volume": 1.0, "guild_id": "100"}},
		{"SOUNDBOARD_SOUNDS", map[string]any{"guild_id": "100", "soundboard_sounds": []any{map[string]any{"name": "bell", "sound_id": "911", "volume": 0.9, "guild_id": "100"}}}},
		{"ENTITLEMENT_CREATE", map[string]any{"id": "920", "sku_id": "921", "application_id": "1001", "type": 8, "deleted": false}},
		{"SUBSCRIPTION_CREATE", map[string]any{"id": "930", "user_id": "803", "sku_ids": []string{"921"}, "entitlement_ids": []string{"920"}, "current_period_start": "2026-01-01T00:00:00Z", "current_period_end": "2026-02-01T00:00:00Z", "status": 0}},
		{"MESSAGE_POLL_VOTE_ADD", map[string]any{"user_id": "803", "channel_id": "200", "message_id": "940", "guild_id": "100", "answer_id": 1}},
		{"INVITE_CREATE", map[string]any{"channel_id": "200", "code": "abc", "created_at": "2026-01-01T00:00:00Z", "guild_id": "100", "max_age": 3600, "max_uses": 0, "temporary": false, "uses": 0}},
		{"WEBHOOKS_UPDATE", map[string]any{"guild_id": "100", "channel_id": "200"}},
		{"TYPING_START", map[string]any{"channel_id": "200", "guild_id": "100", "user_id": "803", "timestamp": 1700000000}},
		{"VOICE_CHANNEL_EFFECT_SEND", map[string]any{"channel_id": "200", "guild_id": "100", "user_id": "803"}},
		{"APPLICATION_COMMAND_PERMISSIONS_UPDATE", map[string]any{"id": "950", "application_id": "1001", "guild_id": "100", "permissions": []any{}}},
		{"GUILD_AUDIT_LOG_ENTRY_CREATE", map[string]any{"id": "960", "action_type": 22, "guild_id": "100"}},
	}

	for idx, ev := range events {
		srv.broadcastDispatch(idx+2, ev.typ, ev.data)
	}

	select {
	case <-doneMarker:
	case <-ctx.Done():
		t.Fatal("timeout waiting for Faz 8 v10 dispatch events")
	}

	// Verify StateCache mutations synced properly.
	if ch, ok, _ := client.State.Channels.Get(ctx, 200); !ok || !ch.LastPinTimestamp.IsValue() {
		t.Fatalf("expected channel 200 LastPinTimestamp updated, got (%+v, %v)", ch, ok)
	}
	if _, ok, _ := client.State.Channels.Get(ctx, 205); !ok {
		t.Fatalf("expected synced thread 205 in StateCache.Channels")
	}
	if g, ok, _ := client.State.Guilds.Get(ctx, 100); !ok || len(g.Stickers) != 1 || g.Stickers[0].Name != "wave" {
		t.Fatalf("expected guild 100 stickers updated, got (%+v, %v)", g.Stickers, ok)
	}
	if _, ok, _ := client.State.StageInstances.Get(ctx, 210); ok {
		t.Fatalf("expected deleted stage instance 210 to be evicted from cache")
	}
	if _, ok, _ := client.State.ScheduledEvents.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 601}); ok {
		t.Fatalf("expected deleted scheduled event 601 to be evicted from cache")
	}
	if _, ok, _ := client.State.SoundboardSounds.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 911}); !ok {
		t.Fatalf("expected SOUNDBOARD_SOUNDS 911 to be cached")
	}
	if _, ok, _ := client.State.SoundboardSounds.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 910}); ok {
		t.Fatalf("expected previous sound 910 to be replaced on SOUNDBOARD_SOUNDS")
	}
	if p, ok, _ := client.State.Presences.Get(ctx, cache.CompositeKey{ScopeID: 100, EntityID: 803}); !ok || p.Status != types.PresenceStatusOnline {
		t.Fatalf("expected presence 803 online, got (%+v, %v)", p, ok)
	}

	requiredKeys := []string{
		"RESUMED", "USER_UPDATE", "GUILD_ROLE_CREATE", "GUILD_ROLE_UPDATE", "GUILD_ROLE_DELETE",
		"GUILD_BAN_ADD", "GUILD_BAN_REMOVE", "GUILD_STICKERS_UPDATE", "THREAD_LIST_SYNC",
		"CHANNEL_PINS_UPDATE", "AUTO_MODERATION_RULE_CREATE", "AUTO_MODERATION_ACTION_EXECUTION",
		"GUILD_SCHEDULED_EVENT_CREATE", "GUILD_SCHEDULED_EVENT_UPDATE", "GUILD_SCHEDULED_EVENT_DELETE",
		"STAGE_INSTANCE_CREATE", "STAGE_INSTANCE_UPDATE", "STAGE_INSTANCE_DELETE",
		"PRESENCE_UPDATE:online", "GUILD_SOUNDBOARD_SOUND_CREATE", "SOUNDBOARD_SOUNDS",
		"ENTITLEMENT_CREATE", "SUBSCRIPTION_CREATE", "MESSAGE_POLL_VOTE_ADD", "INVITE_CREATE",
		"WEBHOOKS_UPDATE", "TYPING_START", "VOICE_CHANNEL_EFFECT_SEND",
		"APPLICATION_COMMAND_PERMISSIONS_UPDATE", "GUILD_AUDIT_LOG_ENTRY_CREATE",
	}
	mu.Lock()
	defer mu.Unlock()
	for _, k := range requiredKeys {
		if counts[k] != 1 {
			t.Fatalf("expected event %s count=1, got %d", k, counts[k])
		}
	}
}

func TestClientJoinVoiceTimeoutSendsOp4Cleanup(t *testing.T) {
	const guildID snowflake.ID = 8801
	const channelID snowflake.ID = 8802

	type op4Record struct {
		GuildID   string  `json:"guild_id"`
		ChannelID *string `json:"channel_id"`
	}
	op4Ch := make(chan op4Record, 4)

	var mainSrv *httptest.Server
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
			sendCh := make(chan any, 8)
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
					var env struct {
						Op types.GatewayOpcode `json:"op"`
						D  op4Record           `json:"d"`
					}
					_ = jsonv2.Unmarshal(raw, &env)
					switch env.Op {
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
						select {
						case op4Ch <- env.D:
						default:
						}
						// Intentionally do not send VOICE_STATE_UPDATE or VOICE_SERVER_UPDATE.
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

	_, err = client.JoinVoice(ctx, guildID, channelID, discord.JoinVoiceOptions{
		Timeout: 120 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("JoinVoice error = %v, want context.DeadlineExceeded", err)
	}

	var first, second op4Record
	select {
	case first = <-op4Ch:
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial Op 4")
	}
	select {
	case second = <-op4Ch:
	case <-ctx.Done():
		t.Fatal("timed out waiting for cleanup Op 4 after JoinVoice timeout")
	}

	if first.ChannelID == nil || *first.ChannelID != channelID.String() {
		t.Fatalf("initial Op 4 = %+v, want channel_id=%s", first, channelID)
	}
	if second.GuildID != guildID.String() || second.ChannelID != nil {
		t.Fatalf("cleanup Op 4 = %+v, want guild_id=%s channel_id=null", second, guildID)
	}

	if err := client.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertNoLibraryGoroutineLeaks(t)
}
