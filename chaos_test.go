package discord_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/cache"
	"github.com/discordgox/discordgox/collectors"
	"github.com/discordgox/discordgox/option"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/discordgox/discordgox/voice"
	"github.com/klauspost/compress/zstd"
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
