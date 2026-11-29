package gateway

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/bitfield"
	"github.com/discordgox/discordgox/types"
)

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
