package voice

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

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
