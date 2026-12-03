package gateway

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/rest"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/types"
	"github.com/klauspost/compress/zstd"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type streamEncoder struct {
	mode CompressionMode
	buf  bytes.Buffer
	zw   *zlib.Writer
	zsw  *zstd.Encoder
}

func newStreamEncoder(mode CompressionMode) (*streamEncoder, error) {
	se := &streamEncoder{mode: mode}
	switch mode {
	case CompressionZlibStream:
		se.zw = zlib.NewWriter(&se.buf)
	case CompressionZstdStream:
		enc, err := zstd.NewWriter(&se.buf)
		if err != nil {
			return nil, err
		}
		se.zsw = enc
	}
	return se, nil
}

func (se *streamEncoder) writeJSON(ctx context.Context, conn *websocket.Conn, payload any) error {
	raw, err := jsonv2.Marshal(payload)
	if err != nil {
		return err
	}
	switch se.mode {
	case CompressionNone:
		return conn.Write(ctx, websocket.MessageText, raw)
	case CompressionZlibStream:
		se.buf.Reset()
		if _, err := se.zw.Write(raw); err != nil {
			return err
		}
		if err := se.zw.Flush(); err != nil {
			return err
		}
		return conn.Write(ctx, websocket.MessageBinary, append([]byte(nil), se.buf.Bytes()...))
	case CompressionZstdStream:
		se.buf.Reset()
		if _, err := se.zsw.Write(raw); err != nil {
			return err
		}
		if err := se.zsw.Flush(); err != nil {
			return err
		}
		return conn.Write(ctx, websocket.MessageBinary, append([]byte(nil), se.buf.Bytes()...))
	default:
		return nil
	}
}

func (se *streamEncoder) close() {
	if se.zw != nil {
		_ = se.zw.Close()
	}
	if se.zsw != nil {
		_ = se.zsw.Close()
	}
}

func TestShardCompressionModesAndHeartbeat(t *testing.T) {
	modes := []struct {
		name string
		mode CompressionMode
	}{
		{"none", CompressionNone},
		{"zlib-stream", CompressionZlibStream},
		{"zstd-stream", CompressionZstdStream},
	}

	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			var gotMessage atomic.Bool
			readyEvt := make(chan struct{})

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.mode != CompressionNone && r.URL.Query().Get("compress") != string(tc.mode) {
					t.Errorf("compress query = %q, want %q", r.URL.Query().Get("compress"), tc.mode)
				}
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()

				enc, err := newStreamEncoder(tc.mode)
				if err != nil {
					t.Error(err)
					return
				}
				defer enc.close()

				ctx := r.Context()
				// 1. Send Op 10 Hello (short 80ms interval to test heartbeat + ACK latency).
				if err := enc.writeJSON(ctx, conn, map[string]any{
					"op": 10,
					"d":  map[string]any{"heartbeat_interval": 80},
				}); err != nil {
					return
				}

				// 2. Expect Op 2 Identify (or Op 1 Heartbeat first).
				identified := false
				acked := false
				for !identified || !acked {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						return
					}
					var frame struct {
						Op types.GatewayOpcode `json:"op"`
					}
					_ = jsonv2.Unmarshal(raw, &frame)
					switch frame.Op {
					case types.GatewayOpHeartbeat:
						_ = enc.writeJSON(ctx, conn, map[string]any{"op": 11, "d": nil})
						acked = true
					case types.GatewayOpIdentify:
						identified = true
						_ = enc.writeJSON(ctx, conn, map[string]any{
							"op": 0,
							"t":  "READY",
							"s":  1,
							"d": map[string]any{
								"v":                  10,
								"user":               map[string]any{"id": "1", "username": "bot", "discriminator": "0"},
								"guilds":             []any{},
								"session_id":         "sess_1",
								"resume_gateway_url": "ws://" + r.Host + "/resume",
							},
						})
						_ = enc.writeJSON(ctx, conn, map[string]any{
							"op": 0,
							"t":  "MESSAGE_CREATE",
							"s":  2,
							"d":  map[string]any{"id": "500", "content": "ping"},
						})
					}
				}

				// Keep reading until client closes.
				for {
					if _, _, err := conn.Read(ctx); err != nil {
						return
					}
				}
			}))
			defer srv.Close()

			sh := NewShard(ShardConfig{
				Token:              "Bot tok",
				Intents:            bitfield.IntentsNonPrivileged,
				GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
				Compression:        tc.mode,
				DisableCompression: tc.mode == CompressionNone,
				InitialJitterFunc:  func(time.Duration) time.Duration { return 5 * time.Millisecond },
				Handler: func(_ context.Context, shardID int, eventType string, data jsontext.Value) {
					if eventType == "MESSAGE_CREATE" && strings.Contains(string(data), `"ping"`) {
						gotMessage.Store(true)
						close(readyEvt)
					}
				},
			})

			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := sh.Connect(ctx); err != nil {
				t.Fatalf("Connect failed: %v", err)
			}

			select {
			case <-readyEvt:
			case <-ctx.Done():
				t.Fatal("timed out waiting for MESSAGE_CREATE dispatch")
			}

			// Wait briefly for heartbeat ACK to settle if needed.
			deadline := time.Now().Add(500 * time.Millisecond)
			for sh.Latency() == 0 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if sh.Latency() == 0 {
				t.Fatal("expected non-zero Heartbeat latency after ACK")
			}
			if !gotMessage.Load() || sh.Sequence() != 2 || sh.Status() != StatusReady {
				t.Fatalf("unexpected shard state: msg=%v seq=%d status=%v", gotMessage.Load(), sh.Sequence(), sh.Status())
			}

			if err := sh.Close(ctx); err != nil {
				t.Fatalf("Close failed: %v", err)
			}
		})
	}
}

func TestShardReconnectAndResume(t *testing.T) {
	var resumeHits atomic.Int32
	resumedSignal := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		enc, err := newStreamEncoder(CompressionZstdStream)
		if err != nil {
			return
		}
		defer enc.close()

		ctx := r.Context()
		_ = enc.writeJSON(ctx, conn, map[string]any{
			"op": 10,
			"d":  map[string]any{"heartbeat_interval": 5000},
		})

		_, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var frame struct {
			Op types.GatewayOpcode `json:"op"`
			D  jsontext.Value      `json:"d"`
		}
		_ = jsonv2.Unmarshal(raw, &frame)

		if frame.Op == types.GatewayOpIdentify {
			_ = enc.writeJSON(ctx, conn, map[string]any{
				"op": 0,
				"t":  "READY",
				"s":  1,
				"d": map[string]any{
					"v":                  10,
					"user":               map[string]any{"id": "1", "username": "bot", "discriminator": "0"},
					"guilds":             []any{},
					"session_id":         "sess_resume_abc",
					"resume_gateway_url": "ws://" + r.Host + "/resume-endpoint",
				},
			})
			// Instruct shard to reconnect (Op 7).
			_ = enc.writeJSON(ctx, conn, map[string]any{"op": 7, "d": nil})
			_, _, _ = conn.Read(ctx)
			return
		}

		if frame.Op == types.GatewayOpResume {
			if r.URL.Path != "/resume-endpoint" {
				t.Errorf("resume dialed %q, want /resume-endpoint", r.URL.Path)
			}
			var res types.ResumeData
			_ = jsonv2.Unmarshal(frame.D, &res)
			if res.SessionID != "sess_resume_abc" || res.Seq != 1 {
				t.Errorf("unexpected ResumeData: %+v", res)
			}
			resumeHits.Add(1)
			_ = enc.writeJSON(ctx, conn, map[string]any{
				"op": 0,
				"t":  "RESUMED",
				"s":  2,
				"d":  map[string]any{},
			})
			close(resumedSignal)
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
			}
		}
	}))
	defer srv.Close()

	store := NewMemorySessionStore()
	sh := NewShard(ShardConfig{
		Token:             "tok",
		Intents:           bitfield.IntentGuilds,
		GatewayURL:        "ws" + strings.TrimPrefix(srv.URL, "http"),
		SessionStore:      store,
		BackoffBase:       10 * time.Millisecond,
		InitialJitterFunc: func(time.Duration) time.Duration { return time.Second },
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	select {
	case <-resumedSignal:
	case <-ctx.Done():
		t.Fatal("timed out waiting for RESUME")
	}

	if resumeHits.Load() != 1 {
		t.Fatalf("resumeHits = %d, want 1", resumeHits.Load())
	}
	if err := sh.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestShardFatalCloseCodeStopsReconnect(t *testing.T) {
	var connections atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := r.Context()
		rawHello, _ := jsonv2.Marshal(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 5000}})
		_ = conn.Write(ctx, websocket.MessageText, rawHello)
		_, _, _ = conn.Read(ctx) // Wait for Identify
		_ = conn.Close(websocket.StatusCode(types.GatewayCloseAuthenticationFailed), "Authentication failed")
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "bad-token",
		Intents:            bitfield.IntentGuilds,
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		BackoffBase:        5 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := sh.Connect(ctx)
	var fatalErr *FatalGatewayError
	if !errors.As(err, &fatalErr) {
		t.Fatalf("expected *FatalGatewayError, got %T (%v)", err, err)
	}
	if fatalErr.Code != types.GatewayCloseAuthenticationFailed {
		t.Fatalf("fatal code = %d, want 4004", fatalErr.Code)
	}
	if connections.Load() != 1 || sh.Status() != StatusClosed {
		t.Fatalf("shard should not retry on 4004: conns=%d status=%v", connections.Load(), sh.Status())
	}
}

func TestManagerMultiShardAndRouting(t *testing.T) {
	var mu sync.Mutex
	identifiedShards := make([]int, 0, 2)
	var identifyTimes []time.Time

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/gateway/bot") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"url":"ws`+strings.TrimPrefix(srvURL, "http")+`","shards":2,"session_start_limit":{"total":1000,"remaining":999,"reset_after":14400000,"max_concurrency":1}}`)
			return
		}

		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		enc, _ := newStreamEncoder(CompressionZstdStream)
		defer enc.close()

		ctx := r.Context()
		_ = enc.writeJSON(ctx, conn, map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 5000}})
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var frame struct {
			D types.IdentifyData `json:"d"`
		}
		_ = jsonv2.Unmarshal(raw, &frame)
		shardID := 0
		if frame.D.Shard != nil {
			shardID = frame.D.Shard[0]
		}

		mu.Lock()
		identifiedShards = append(identifiedShards, shardID)
		identifyTimes = append(identifyTimes, time.Now())
		mu.Unlock()

		_ = enc.writeJSON(ctx, conn, map[string]any{
			"op": 0,
			"t":  "READY",
			"s":  1,
			"d": map[string]any{
				"v":                  10,
				"user":               map[string]any{"id": "1", "username": "bot", "discriminator": "0"},
				"guilds":             []any{},
				"session_id":         "sess",
				"resume_gateway_url": "ws" + strings.TrimPrefix(srvURL, "http"),
				"shard":              []int{shardID, 2},
			},
		})

		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	restClient := rest.New("tok", rest.WithBaseURL(srv.URL))
	mgr := NewManager(ManagerConfig{
		Token:             "tok",
		Intents:           bitfield.IntentGuilds,
		REST:              restClient,
		IdentifyWindow:    120 * time.Millisecond,
		InitialJitterFunc: func(time.Duration) time.Duration { return time.Second },
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Manager.Start failed: %v", err)
	}

	if len(mgr.Shards()) != 2 {
		t.Fatalf("shard count = %d, want 2", len(mgr.Shards()))
	}

	// Guild ID with bit 22 == 1 routes to shard 1; bit 22 == 0 routes to shard 0 for shardCount=2.
	if got := mgr.ShardForGuild(snowflake.ID(1 << 22)); got != 1 {
		t.Fatalf("ShardForGuild(1<<22) = %d, want 1", got)
	}
	if got := mgr.ShardForGuild(snowflake.ID(2 << 22)); got != 0 {
		t.Fatalf("ShardForGuild(2<<22) = %d, want 0", got)
	}

	mu.Lock()
	if len(identifiedShards) != 2 {
		t.Fatalf("identifiedShards = %v, want 2 shards", identifiedShards)
	}
	delta := identifyTimes[1].Sub(identifyTimes[0])
	mu.Unlock()
	if delta < 60*time.Millisecond {
		t.Fatalf("IdentifyThrottler did not enforce max_concurrency=1 window (delta=%v)", delta)
	}

	if err := mgr.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestShardZombieHeartbeatAndInvalidSession(t *testing.T) {
	var connNum atomic.Int32
	var closeCodes []websocket.StatusCode
	var mu sync.Mutex
	secondIdentify := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connNum.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := r.Context()
		hello, _ := jsonv2.Marshal(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 35}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		switch n {
		case 1:
			// Connection 1: IDENTIFY -> READY, then ignore heartbeats so shard detects zombie and closes with 4200.
			_, _, err := conn.Read(ctx)
			if err != nil {
				return
			}
			ready, _ := jsonv2.Marshal(map[string]any{
				"op": 0, "t": "READY", "s": 1,
				"d": map[string]any{"v": 10, "user": map[string]any{"id": "1", "username": "bot", "discriminator": "0"}, "guilds": []any{}, "session_id": "s1", "resume_gateway_url": "ws://" + r.Host},
			})
			_ = conn.Write(ctx, websocket.MessageText, ready)
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					mu.Lock()
					closeCodes = append(closeCodes, websocket.CloseStatus(err))
					mu.Unlock()
					return
				}
			}
		case 2:
			// Connection 2: expects RESUME, then replies with Op 9 InvalidSession (resumable=false).
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var f struct {
				Op types.GatewayOpcode `json:"op"`
			}
			_ = jsonv2.Unmarshal(raw, &f)
			if f.Op != types.GatewayOpResume {
				t.Errorf("conn 2 expected Op 6 Resume, got Op %d", f.Op)
			}
			inv, _ := jsonv2.Marshal(map[string]any{"op": 9, "d": false})
			_ = conn.Write(ctx, websocket.MessageText, inv)
			_, _, _ = conn.Read(ctx)
		default:
			// Connection 3: after non-resumable Op 9, must send fresh Op 2 Identify!
			for {
				_, raw, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var f struct {
					Op types.GatewayOpcode `json:"op"`
				}
				_ = jsonv2.Unmarshal(raw, &f)
				if f.Op == types.GatewayOpIdentify {
					ready, _ := jsonv2.Marshal(map[string]any{
						"op": 0, "t": "READY", "s": 1,
						"d": map[string]any{"v": 10, "user": map[string]any{"id": "1", "username": "bot", "discriminator": "0"}, "guilds": []any{}, "session_id": "s2", "resume_gateway_url": "ws://" + r.Host},
					})
					_ = conn.Write(ctx, websocket.MessageText, ready)
					select {
					case <-secondIdentify:
					default:
						close(secondIdentify)
					}
				}
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		Intents:            bitfield.IntentGuilds,
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		Throttler:          NewMemoryIdentifyThrottler(1, 10*time.Millisecond),
		BackoffBase:        5 * time.Millisecond,
		InitialJitterFunc:  func(time.Duration) time.Duration { return 5 * time.Millisecond },
	})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	select {
	case <-secondIdentify:
	case <-ctx.Done():
		t.Fatal("timed out waiting for fresh Identify after zombie + Op 9")
	}

	mu.Lock()
	gotCodes := append([]websocket.StatusCode(nil), closeCodes...)
	mu.Unlock()
	if len(gotCodes) == 0 || gotCodes[0] != CloseCodeResuming {
		t.Fatalf("zombie disconnect close code = %v, want 4200", gotCodes)
	}

	if err := sh.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestShardDecompressedBombLimit(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		enc, err := newStreamEncoder(CompressionZstdStream)
		if err != nil {
			t.Error(err)
			return
		}
		defer enc.close()

		// Send a tiny compressed payload that expands into > 4 KiB JSON.
		_ = enc.writeJSON(r.Context(), conn, map[string]any{
			"op": 0,
			"t":  "READY",
			"s":  1,
			"d": map[string]any{
				"pad": strings.Repeat("A", 8192),
			},
		})
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "?compress=zstd-stream"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.CloseNow()

	pr := newPayloadReader(conn, CompressionZstdStream)
	pr.maxDecompBytes = 1024
	defer func() { _ = pr.Close() }()

	_, err = pr.Next(ctx)
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("Next error = %v, want ErrFrameTooLarge", err)
	}
}

func TestShardCloseBeforeConnect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sh := NewShard(ShardConfig{
		Token:      "tok",
		GatewayURL: "ws://127.0.0.1:1",
	})
	if err := sh.Close(ctx); err != nil {
		t.Fatalf("Close before Connect: %v", err)
	}
	if err := sh.Close(ctx); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := sh.Connect(ctx); err == nil {
		t.Fatal("expected Connect after Close to return error")
	}
}

func TestManagerDoubleStartAndCloseResumable(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	closeCodeCh := make(chan websocket.StatusCode, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		for {
			_, _, err := conn.Read(r.Context())
			if err != nil {
				select {
				case closeCodeCh <- websocket.CloseStatus(err):
				default:
				}
				return
			}
		}
	}))
	defer srv.Close()

	store := NewMemorySessionStore()
	mgr := NewManager(ManagerConfig{
		Token:              "tok",
		Intents:            bitfield.IntentGuilds,
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		ShardCount:         1,
		DisableCompression: true,
		SessionStore:       store,
		InitialJitterFunc:  func(time.Duration) time.Duration { return time.Hour },
	})
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Manager.Start: %v", err)
	}
	if err := mgr.Start(ctx); err == nil {
		t.Fatal("expected second Manager.Start to fail")
	}
	if err := mgr.CloseResumable(ctx); err != nil {
		t.Fatalf("CloseResumable: %v", err)
	}
	sess, err := store.Load(ctx, 0)
	if err != nil || sess == nil || sess.SessionID != "s1" {
		t.Fatalf("expected session retained after CloseResumable, got sess=%+v err=%v", sess, err)
	}
	select {
	case got := <-closeCodeCh:
		if got != CloseCodeResuming {
			t.Fatalf("close code = %v, want %v", got, CloseCodeResuming)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for server close status")
	}
}

func TestShardServerHeartbeatDoesNotTriggerZombie(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var conns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conns.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60}}`))
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		// Server-initiated Op 1 request must not poison awaitingAck across the next scheduled tick.
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":1,"d":null}`))
		for {
			_, raw, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var pkt struct {
				Op types.GatewayOpcode `json:"op"`
				D  jsontext.Value      `json:"d"`
			}
			_ = jsonv2.Unmarshal(raw, &pkt)
			if pkt.Op == types.GatewayOpHeartbeat {
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":11}`))
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		InitialJitterFunc:  func(time.Duration) time.Duration { return 30 * time.Millisecond },
	})
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sh.Close(context.Background()) }()
	time.Sleep(150 * time.Millisecond)
	if n := conns.Load(); n != 1 {
		t.Fatalf("connection count = %d, want 1 (false zombie reconnect)", n)
	}
}

type orderRecordingThrottler struct {
	mu     sync.Mutex
	events *[]string
}

func (o *orderRecordingThrottler) WaitForIdentify(context.Context, int) error {
	o.mu.Lock()
	*o.events = append(*o.events, "throttle")
	o.mu.Unlock()
	return nil
}

func TestShardThrottlesIdentifyBeforeDial(t *testing.T) {
	t.Parallel()
	var events []string
	throttler := &orderRecordingThrottler{events: &events}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		throttler.mu.Lock()
		events = append(events, "dial")
		throttler.mu.Unlock()
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		<-r.Context().Done()
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		Throttler:          throttler,
		InitialJitterFunc:  func(time.Duration) time.Duration { return time.Hour },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sh.Close(context.Background()) }()

	throttler.mu.Lock()
	got := append([]string(nil), events...)
	throttler.mu.Unlock()
	if len(got) < 2 || got[0] != "throttle" || got[1] != "dial" {
		t.Fatalf("event order = %v, want [throttle, dial]", got)
	}
}

func TestManagerStartResetsStartedOnFailure(t *testing.T) {
	t.Parallel()
	var failBot atomic.Bool
	failBot.Store(true)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/gateway/bot") {
			if failBot.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"message":"err"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"url":"ws`+strings.TrimPrefix(srvURL, "http")+`","shards":1,"session_start_limit":{"total":1000,"remaining":999,"reset_after":14400000,"max_concurrency":1}}`)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		<-r.Context().Done()
	}))
	defer srv.Close()
	srvURL = srv.URL

	rc := rest.New("tok", rest.WithBaseURL(srv.URL), rest.WithMaxRetries(0))
	mgr := NewManager(ManagerConfig{
		Token:              "tok",
		REST:               rc,
		DisableCompression: true,
		InitialJitterFunc:  func(time.Duration) time.Duration { return time.Hour },
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := mgr.Start(ctx); err == nil {
		t.Fatal("expected initial Start to fail")
	}

	failBot.Store(false)
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("second Start failed after error rollback: %v", err)
	}
	_ = mgr.Close(ctx)
}

func TestShardResumeRejectsMismatchedShardCount(t *testing.T) {
	t.Parallel()
	var gotOp atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		_, raw, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var pkt struct {
			Op types.GatewayOpcode `json:"op"`
		}
		_ = jsonv2.Unmarshal(raw, &pkt)
		gotOp.Store(int32(pkt.Op))
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"fresh-s","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(ready))
		<-r.Context().Done()
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	store := NewMemorySessionStore()
	ctx := context.Background()
	_ = store.Save(ctx, SessionInfo{
		SessionID:  "stale-sess",
		Sequence:   99,
		ResumeURL:  wsURL,
		ShardID:    0,
		ShardCount: 4,
	})

	sh := NewShard(ShardConfig{
		Token:              "tok",
		ShardID:            0,
		ShardCount:         8,
		GatewayURL:         wsURL,
		DisableCompression: true,
		SessionStore:       store,
		InitialJitterFunc:  func(time.Duration) time.Duration { return time.Hour },
	})
	connCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := sh.Connect(connCtx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sh.Close(context.Background()) }()

	if types.GatewayOpcode(gotOp.Load()) != types.GatewayOpIdentify {
		t.Fatalf("expected Op 2 Identify on ShardCount mismatch, got Op %d", gotOp.Load())
	}
}

func TestShardSendBudgetSlidingWindow(t *testing.T) {
	t.Parallel()

	var clockMu sync.Mutex
	fakeNow := time.Unix(59, 0)
	var slept []time.Duration
	wakeCh := make(chan struct{}, 1)

	sh := NewShard(ShardConfig{Token: "tok", GatewayURL: "ws://127.0.0.1:1"})
	sh.nowFunc = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	}
	sh.sleepBudget = func(ctx context.Context, d time.Duration) error {
		clockMu.Lock()
		slept = append(slept, d)
		clockMu.Unlock()
		select {
		case wakeCh <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}

	// Fill all 115 slots at t=59s.
	for range maxShardSendsPerMinute {
		if err := sh.waitSendBudget(context.Background()); err != nil {
			t.Fatalf("first batch waitSendBudget: %v", err)
		}
	}

	// Move to t=61s (start of next minute): sliding window must still block because
	// all 115 sends happened 2s ago.
	clockMu.Lock()
	fakeNow = time.Unix(61, 0)
	clockMu.Unlock()

	blockCtx, blockCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- sh.waitSendBudget(blockCtx)
	}()

	<-wakeCh
	blockCancel()
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on blocked sliding window, got %v", err)
	}
	clockMu.Lock()
	if len(slept) == 0 || slept[0] != 58*time.Second {
		clockMu.Unlock()
		t.Fatalf("expected 58s wait at t=61s, got %v", slept)
	}
	clockMu.Unlock()

	// Advance past 60s from t=59s (t=119s): all 115 slots free up.
	clockMu.Lock()
	fakeNow = time.Unix(119, 0)
	clockMu.Unlock()
	for range maxShardSendsPerMinute {
		if err := sh.waitSendBudget(context.Background()); err != nil {
			t.Fatalf("post-window waitSendBudget: %v", err)
		}
	}
}

func TestShardOp9InvalidSessionMinBackoff(t *testing.T) {
	t.Parallel()

	var connNum atomic.Int32
	var op9At atomic.Int64
	secondDialAt := make(chan time.Time, 1)
	readyCh := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := connNum.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		if n == 2 {
			select {
			case secondDialAt <- time.Now():
			default:
			}
		}

		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":60000}}`))
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(ctx, websocket.MessageText, []byte(ready))
		if n == 1 {
			op9At.Store(time.Now().UnixNano())
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":9,"d":false}`))
		} else {
			select {
			case <-readyCh:
			default:
				close(readyCh)
			}
		}
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		Throttler:          NewMemoryIdentifyThrottler(1, 5*time.Millisecond),
		BackoffBase:        10 * time.Millisecond,
		InitialJitterFunc:  func(time.Duration) time.Duration { return time.Hour },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sh.Close(context.Background()) }()

	select {
	case dialed := <-secondDialAt:
		elapsed := dialed.Sub(time.Unix(0, op9At.Load()))
		if elapsed < 950*time.Millisecond || elapsed > 6*time.Second {
			t.Fatalf("Op 9 reconnect delay = %v, want within [1s, 5s]", elapsed)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect after Op 9")
	}
	select {
	case <-readyCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for second READY")
	}
}

type blockingTailReader struct {
	payload []byte
	readOne bool
	unblock chan struct{}
}

func (b *blockingTailReader) Read(p []byte) (int, error) {
	if !b.readOne {
		b.readOne = true
		n := copy(p, b.payload)
		return n, nil
	}
	<-b.unblock
	return 0, io.EOF
}

func TestLimitedDecompReaderExactLimitNoBlockingProbe(t *testing.T) {
	t.Parallel()

	payload := []byte(`{"a":1}`)
	unblock := make(chan struct{})
	defer close(unblock)

	lr := &limitedDecompReader{
		r:         &blockingTailReader{payload: payload, unblock: unblock},
		remaining: int64(len(payload)),
	}
	dec := jsontext.NewDecoder(lr)

	done := make(chan error, 1)
	go func() {
		val, err := dec.ReadValue()
		if err != nil {
			done <- err
			return
		}
		if string(val) != string(payload) {
			done <- errors.New("payload mismatch")
			return
		}
		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReadValue at exact limit failed: %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("limitedDecompReader blocked waiting on tail byte after exact-limit JSON value")
	}

	over := &limitedDecompReader{
		r:         bytes.NewReader(append([]byte{}, append(payload, ' ')...)),
		remaining: int64(len(payload)),
	}
	if _, err := io.ReadAll(over); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("1 byte over limit = %v, want ErrFrameTooLarge", err)
	}
}

func TestShardAsyncHandlerQueuePreventsZombieHeartbeat(t *testing.T) {
	t.Parallel()

	var conns atomic.Int32
	handled := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conns.Add(1)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":40}}`))
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(ctx, websocket.MessageText, []byte(ready))
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":2,"t":"MESSAGE_CREATE","d":{"id":"10"}}`))

		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var pkt struct {
				Op types.GatewayOpcode `json:"op"`
			}
			_ = jsonv2.Unmarshal(raw, &pkt)
			if pkt.Op == types.GatewayOpHeartbeat {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":11}`))
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		HandlerQueueSize:   16,
		InitialJitterFunc:  func(time.Duration) time.Duration { return 10 * time.Millisecond },
		Handler: func(_ context.Context, _ int, ev string, _ jsontext.Value) {
			if ev == "MESSAGE_CREATE" {
				time.Sleep(140 * time.Millisecond)
				select {
				case handled <- struct{}{}:
				default:
				}
			}
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sh.Close(context.Background()) }()

	select {
	case <-handled:
	case <-ctx.Done():
		t.Fatal("timed out waiting for async handler")
	}
	if n := conns.Load(); n != 1 {
		t.Fatalf("connection count = %d, want 1 (slow async handler should not trigger zombie)", n)
	}
}

func TestShardHandlerQueueReadyOrdering(t *testing.T) {
	t.Parallel()

	readyStarted := make(chan struct{})
	releaseReady := make(chan struct{})
	var readyProcessed atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":5000}}`))
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
		_ = conn.Write(ctx, websocket.MessageText, []byte(ready))
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		HandlerQueueSize:   8,
		InitialJitterFunc:  func(time.Duration) time.Duration { return 5 * time.Millisecond },
		Handler: func(_ context.Context, _ int, ev string, _ jsontext.Value) {
			if ev == "READY" {
				close(readyStarted)
				<-releaseReady
				readyProcessed.Store(true)
			}
		},
	})

	connectDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		connectDone <- sh.Connect(ctx)
	}()

	select {
	case <-readyStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for READY handler")
	}

	// Ready() / Connect() must NOT complete while the READY handler is still blocked.
	select {
	case err := <-connectDone:
		t.Fatalf("Connect returned early before READY handler completed: %v", err)
	case <-time.After(60 * time.Millisecond):
	}
	if readyProcessed.Load() {
		t.Fatal("readyProcessed unexpectedly true before release")
	}

	close(releaseReady)
	select {
	case err := <-connectDone:
		if err != nil {
			t.Fatalf("Connect: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Connect after READY release")
	}
	if !readyProcessed.Load() {
		t.Fatal("expected readyProcessed to be true when Connect returned")
	}
	_ = sh.Close(context.Background())
}

type recordingSessionStore struct {
	inner     *MemorySessionStore
	mu        sync.Mutex
	onSave    func(SessionInfo)
	savedSeqs []int64
}

func (r *recordingSessionStore) Load(ctx context.Context, shardID int) (*SessionInfo, error) {
	return r.inner.Load(ctx, shardID)
}

func (r *recordingSessionStore) Save(ctx context.Context, info SessionInfo) error {
	r.mu.Lock()
	r.savedSeqs = append(r.savedSeqs, info.Sequence)
	cb := r.onSave
	r.mu.Unlock()
	if cb != nil {
		cb(info)
	}
	return r.inner.Save(ctx, info)
}

func (r *recordingSessionStore) Delete(ctx context.Context, shardID int) error {
	return r.inner.Delete(ctx, shardID)
}

func TestShardHandlerQueueDrainsOnReconnectAndCloseResumable(t *testing.T) {
	t.Parallel()

	var (
		handledCount   atomic.Int32
		handlerCtxErrs atomic.Int32
		sawSeq3AtSave  atomic.Bool
		connNum        atomic.Int32
		reconnectSeen  = make(chan struct{})
	)

	store := &recordingSessionStore{
		inner: NewMemorySessionStore(),
		onSave: func(info SessionInfo) {
			if info.Sequence == 3 && handledCount.Load() == 2 {
				sawSeq3AtSave.Store(true)
			}
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		n := connNum.Add(1)
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":5000}}`))
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		if n == 1 {
			ready := `{"op":0,"s":1,"t":"READY","d":{"v":10,"user":{"id":"1","username":"b"},"guilds":[],"session_id":"s1","resume_gateway_url":"ws://` + r.Host + `"}}`
			_ = conn.Write(ctx, websocket.MessageText, []byte(ready))
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":2,"t":"MESSAGE_CREATE","d":{"id":"m1"}}`))
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":3,"t":"MESSAGE_CREATE","d":{"id":"m2"}}`))
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":7,"d":null}`))
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					return
				}
			}
		}

		// Second connection receives RESUME.
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":4,"t":"RESUMED","d":{}}`))
		close(reconnectSeen)
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"op":0,"s":5,"t":"MESSAGE_CREATE","d":{"id":"m3"}}`))
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	sh := NewShard(ShardConfig{
		Token:              "tok",
		GatewayURL:         "ws" + strings.TrimPrefix(srv.URL, "http"),
		DisableCompression: true,
		SessionStore:       store,
		HandlerQueueSize:   16,
		BackoffBase:        10 * time.Millisecond,
		BackoffMax:         20 * time.Millisecond,
		InitialJitterFunc:  func(time.Duration) time.Duration { return 5 * time.Millisecond },
		Handler: func(ctx context.Context, _ int, ev string, _ jsontext.Value) {
			if ev == "MESSAGE_CREATE" {
				if handledCount.Load() == 0 {
					// Block first message briefly so s=3 and Op 7 arrive while buffered.
					time.Sleep(40 * time.Millisecond)
				}
				if ctx.Err() != nil {
					handlerCtxErrs.Add(1)
				}
				handledCount.Add(1)
			}
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sh.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	select {
	case <-reconnectSeen:
	case <-ctx.Done():
		t.Fatal("timed out waiting for reconnect")
	}

	// Give s=5 a moment to arrive, then CloseResumable and verify all 3 messages ran.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && handledCount.Load() < 3 {
		time.Sleep(10 * time.Millisecond)
	}
	if err := sh.CloseResumable(ctx); err != nil {
		t.Fatalf("CloseResumable: %v", err)
	}

	if got := handledCount.Load(); got != 3 {
		t.Fatalf("handledCount = %d, want 3", got)
	}
	if errs := handlerCtxErrs.Load(); errs != 0 {
		t.Fatalf("handlerCtxErrs = %d, want 0 (drained events must receive non-canceled ctx)", errs)
	}
	if !sawSeq3AtSave.Load() {
		t.Fatalf("expected SessionStore.Save(seq=3) only after both pre-reconnect events finished")
	}
	persisted, err := store.Load(context.Background(), 0)
	if err != nil || persisted == nil || persisted.Sequence != 5 {
		t.Fatalf("persisted session = %+v (%v), want Sequence 5", persisted, err)
	}
}

func TestShardSendReReadsConnAfterBudgetWait(t *testing.T) {
	t.Parallel()

	oldSrvRecv := make(chan string, 1)
	newSrvRecv := make(chan string, 1)

	makeWSPair := func(recv chan<- string) (*httptest.Server, *websocket.Conn) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			for {
				_, msg, err := c.Read(r.Context())
				if err != nil {
					return
				}
				select {
				case recv <- string(msg):
				default:
				}
			}
		}))
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		c, _, err := websocket.Dial(context.Background(), wsURL, nil)
		if err != nil {
			srv.Close()
			t.Fatalf("websocket.Dial: %v", err)
		}
		return srv, c
	}

	oldSrv, oldConn := makeWSPair(oldSrvRecv)
	defer oldSrv.Close()
	defer oldConn.CloseNow()

	newSrv, newConn := makeWSPair(newSrvRecv)
	defer newSrv.Close()
	defer newConn.CloseNow()

	var clockMu sync.Mutex
	fakeNow := time.Unix(0, 0)
	sh := NewShard(ShardConfig{Token: "tok", GatewayURL: "ws://127.0.0.1:1"})
	sh.nowFunc = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	}

	for range maxShardSendsPerMinute {
		if err := sh.waitSendBudget(context.Background()); err != nil {
			t.Fatalf("warmup waitSendBudget: %v", err)
		}
	}

	sh.setConn(oldConn)
	sh.sleepBudget = func(_ context.Context, _ time.Duration) error {
		// Simulate reconnect completing during send-budget backoff.
		sh.clearConn(oldConn, CloseCodeResuming, "reconnect")
		sh.setConn(newConn)
		clockMu.Lock()
		fakeNow = fakeNow.Add(2 * time.Minute)
		clockMu.Unlock()
		return nil
	}

	if err := sh.Send(context.Background(), types.GatewayOpPresenceUpdate, map[string]string{"status": "idle"}); err != nil {
		t.Fatalf("Send after reconnect = %v, want nil", err)
	}

	select {
	case msg := <-newSrvRecv:
		if !strings.Contains(msg, "idle") {
			t.Fatalf("newConn received %q, want idle payload", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected Send to transmit on newConn")
	}
	select {
	case msg := <-oldSrvRecv:
		t.Fatalf("oldConn unexpectedly received %q", msg)
	default:
	}

	// Clearing conn to nil during budget wait must fail cleanly with not-connected.
	sh.sleepBudget = func(_ context.Context, _ time.Duration) error {
		sh.clearConn(newConn, CloseCodeResuming, "dropped")
		clockMu.Lock()
		fakeNow = fakeNow.Add(2 * time.Minute)
		clockMu.Unlock()
		return nil
	}
	clockMu.Lock()
	// Exhaust budget again at current fakeNow.
	clockMu.Unlock()
	for range maxShardSendsPerMinute - 1 {
		if err := sh.waitSendBudget(context.Background()); err != nil {
			t.Fatalf("refill waitSendBudget: %v", err)
		}
	}
	if err := sh.Send(context.Background(), types.GatewayOpPresenceUpdate, map[string]string{"status": "dnd"}); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("Send with cleared conn = %v, want not connected error", err)
	}
}
