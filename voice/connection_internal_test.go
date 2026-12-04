package voice

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/snowflake"
)

type resetCountingEngine struct{}

func (resetCountingEngine) MaxProtocolVersion() int { return 1 }
func (resetCountingEngine) Reinit(int, snowflake.ID, snowflake.ID) ([]byte, error) {
	return nil, nil
}
func (resetCountingEngine) Reset() error                          { return nil }
func (resetCountingEngine) Close() error                          { return nil }
func (resetCountingEngine) Ready() bool                           { return true }
func (resetCountingEngine) CanEncrypt() bool                      { return true }
func (resetCountingEngine) CanPassthrough(snowflake.ID) bool      { return false }
func (resetCountingEngine) SetPassthroughMode(bool, int)          {}
func (resetCountingEngine) SetExternalSender([]byte) error        { return nil }
func (resetCountingEngine) AddUser(snowflake.ID) error            { return nil }
func (resetCountingEngine) RemoveUser(snowflake.ID)               {}
func (resetCountingEngine) AssignSSRCToCodec(uint32, uint8) error { return nil }
func (resetCountingEngine) ProcessProposals(uint8, []byte, []snowflake.ID) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (resetCountingEngine) ProcessCommit([]byte) error                  { return nil }
func (resetCountingEngine) ProcessWelcome([]byte, []snowflake.ID) error { return nil }
func (resetCountingEngine) PrepareTransition(uint16, int) error         { return nil }
func (resetCountingEngine) ExecuteTransition(uint16) (bool, error)      { return true, nil }
func (resetCountingEngine) EncryptAudio(opus []byte) ([]byte, error)    { return opus, nil }
func (resetCountingEngine) DecryptAudio(_ snowflake.ID, b []byte) ([]byte, error) {
	return b, nil
}

func TestActivateMediaAbortsOnCancelOrNilUDP(t *testing.T) {
	t.Parallel()

	key := make([]byte, 32)
	_, _ = rand.Read(key)

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	vc := NewConnection(Config{
		GuildID:    1,
		ChannelID:  2,
		UserID:     3,
		SessionID:  "s",
		Endpoint:   "wss://127.0.0.1:1",
		Token:      "t",
		DAVEEngine: resetCountingEngine{},
	})

	// 1. Canceled context must abort even when udpConn is present.
	vc.mediaMu.Lock()
	vc.udpConn = c1
	vc.mediaMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var wg sync.WaitGroup
	err := vc.activateMedia(ctx, nil, SessionDescriptionData{
		Mode:                EncryptionAEADAES256GCMRTPSize,
		SecretKey:           SecretKey(append([]byte(nil), key...)),
		DaveProtocolVersion: 1,
	}, &wg)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("activateMedia(canceled) = %v, want context.Canceled", err)
	}
	if vc.Status() == StatusReady || vc.currentDAVE() != nil {
		t.Fatalf("activateMedia mutated state on canceled ctx: status=%v dave=%v", vc.Status(), vc.currentDAVE())
	}

	// 2. Nil udpConn (cleared by closeMedia during reconnect) must also abort before StatusReady.
	vc.mediaMu.Lock()
	vc.udpConn = nil
	vc.mediaMu.Unlock()

	err = vc.activateMedia(context.Background(), nil, SessionDescriptionData{
		Mode:                EncryptionAEADAES256GCMRTPSize,
		SecretKey:           SecretKey(append([]byte(nil), key...)),
		DaveProtocolVersion: 1,
	}, &wg)
	if err == nil {
		t.Fatal("expected error from activateMedia when udpConn is nil")
	}
	if vc.Status() == StatusReady || vc.currentDAVE() != nil {
		t.Fatalf("activateMedia mutated state with nil udpConn: status=%v dave=%v", vc.Status(), vc.currentDAVE())
	}
	wg.Wait()
}

func TestRunSessionEmptyEndpointReturnsImmediateNotFatal(t *testing.T) {
	t.Parallel()

	// 1. Calling runSession after Suspend cleared endpoint & set forceFreshIdent
	// must not fail with fatalErr or permanently close the connection.
	vc := NewConnection(Config{
		GuildID:   1,
		ChannelID: 2,
		UserID:    3,
		SessionID: "s",
		Endpoint:  "wss://127.0.0.1:1",
		Token:     "t",
	})
	if err := vc.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	res := vc.runSession(context.Background())
	if res.fatalErr != nil || !res.immediate {
		t.Fatalf("runSession after Suspend = %+v, want fatalErr=nil, immediate=true", res)
	}
	if vc.Err() != nil || vc.Status() == StatusClosed {
		t.Fatalf("connection entered fatal closed state: status=%v err=%v", vc.Status(), vc.Err())
	}

	// 2. Concurrent Suspend right at runLoop start must leave runLoop suspended (Done open, Err nil)
	// until Close(ctx) shuts it down cleanly.
	vc2 := NewConnection(Config{
		GuildID:          1,
		ChannelID:        2,
		UserID:           3,
		SessionID:        "s",
		Endpoint:         "wss://127.0.0.1:1",
		Token:            "t",
		HandshakeTimeout: 200 * time.Millisecond,
	})
	runCtx, runCancel := context.WithCancel(context.Background())
	vc2.startMu.Lock()
	vc2.runCancel = runCancel
	vc2.startMu.Unlock()
	go vc2.runLoop(runCtx)

	if err := vc2.Suspend(); err != nil {
		t.Fatalf("vc2.Suspend: %v", err)
	}
	time.Sleep(30 * time.Millisecond)

	select {
	case <-vc2.Done():
		t.Fatalf("runLoop exited prematurely after Suspend: status=%v err=%v", vc2.Status(), vc2.Err())
	default:
	}
	if vc2.Err() != nil || vc2.Status() == StatusClosed {
		t.Fatalf("vc2 unexpectedly failed: status=%v err=%v", vc2.Status(), vc2.Err())
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer closeCancel()
	if err := vc2.Close(closeCtx); err != nil {
		t.Fatalf("vc2.Close: %v", err)
	}
}

type stallingConn struct {
	net.Conn
	blockWrites *atomic.Bool

	mu            sync.Mutex
	writeDeadline time.Time
	deadlineCh    chan struct{}
	closeCh       chan struct{}
	closeOnce     sync.Once
}

func newStallingConn(conn net.Conn, blockWrites *atomic.Bool) *stallingConn {
	return &stallingConn{
		Conn:        conn,
		blockWrites: blockWrites,
		deadlineCh:  make(chan struct{}),
		closeCh:     make(chan struct{}),
	}
}

func (c *stallingConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDeadline = t
	close(c.deadlineCh)
	c.deadlineCh = make(chan struct{})
	c.mu.Unlock()
	return c.Conn.SetWriteDeadline(t)
}

func (c *stallingConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDeadline = t
	close(c.deadlineCh)
	c.deadlineCh = make(chan struct{})
	c.mu.Unlock()
	return c.Conn.SetDeadline(t)
}

func (c *stallingConn) Close() error {
	c.closeOnce.Do(func() { close(c.closeCh) })
	return c.Conn.Close()
}

func (c *stallingConn) Write(b []byte) (int, error) {
	if !c.blockWrites.Load() {
		return c.Conn.Write(b)
	}
	for {
		c.mu.Lock()
		dl := c.writeDeadline
		ch := c.deadlineCh
		c.mu.Unlock()

		var timer *time.Timer
		var timerC <-chan time.Time
		if !dl.IsZero() {
			wait := time.Until(dl)
			if wait <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			timer = time.NewTimer(wait)
			timerC = timer.C
		}

		select {
		case <-c.closeCh:
			if timer != nil {
				timer.Stop()
			}
			return 0, net.ErrClosed
		case <-ch:
			if timer != nil {
				timer.Stop()
			}
		case <-timerC:
			return 0, os.ErrDeadlineExceeded
		}
	}
}

func TestHeartbeatLoopClosesWSOnWriteFailure(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		for {
			if _, _, err := ws.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	var blockWrites atomic.Bool
	dialer := &net.Dialer{}
	httpClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				raw, err := dialer.DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				return newStallingConn(raw, &blockWrites), nil
			},
		},
	}

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer dialCancel()
	ws, _, err := websocket.Dial(dialCtx, "ws"+srv.URL[4:], &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		t.Fatalf("dial test ws: %v", err)
	}
	defer ws.CloseNow()

	vc := NewConnection(Config{
		GuildID:   1,
		ChannelID: 2,
		UserID:    3,
		SessionID: "s",
		Endpoint:  srv.URL,
		Token:     "t",
	})
	vc.writeTimeout = 40 * time.Millisecond

	sessCtx, sessCancel := context.WithCancel(context.Background())
	defer sessCancel()

	readErrCh := make(chan error, 1)
	go func() {
		_, _, rerr := ws.Read(sessCtx)
		readErrCh <- rerr
	}()

	blockWrites.Store(true)
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		vc.heartbeatLoop(sessCtx, ws, 20*time.Millisecond)
	}()

	select {
	case <-hbDone:
	case <-time.After(2 * time.Second):
		t.Fatal("heartbeatLoop did not exit after write failure")
	}

	select {
	case rerr := <-readErrCh:
		if rerr == nil {
			t.Fatal("expected ws.Read to fail after heartbeat write failure, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ws.Read stayed blocked after heartbeat write failure")
	}
}
