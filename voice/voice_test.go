package voice_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/discordgox/discordgox/snowflake"
	"github.com/discordgox/discordgox/voice"
)

func TestIPDiscoveryAndULEB128(t *testing.T) {
	t.Parallel()

	req := voice.BuildIPDiscoveryPacket(0x12345678)
	if binary.BigEndian.Uint16(req[0:2]) != 1 || binary.BigEndian.Uint16(req[2:4]) != 70 {
		t.Fatalf("unexpected header: %x", req[:8])
	}
	if binary.BigEndian.Uint32(req[4:8]) != 0x12345678 {
		t.Fatalf("unexpected SSRC: %x", req[4:8])
	}

	var resp [voice.IPDiscoveryPacketSize]byte
	binary.BigEndian.PutUint16(resp[0:2], 2)
	binary.BigEndian.PutUint16(resp[2:4], 70)
	binary.BigEndian.PutUint32(resp[4:8], 0x12345678)
	copy(resp[8:72], "203.0.113.42")
	binary.BigEndian.PutUint16(resp[72:74], 51234)

	ip, port, err := voice.ParseIPDiscoveryPacket(resp[:])
	if err != nil {
		t.Fatalf("ParseIPDiscoveryPacket: %v", err)
	}
	if ip != "203.0.113.42" || port != 51234 {
		t.Fatalf("got (%q, %d), want (203.0.113.42, 51234)", ip, port)
	}

	// Test ULEB128 roundtrip & DAVE magic footer check.
	for _, v := range []uint64{0, 1, 127, 128, 16384, 1<<35 + 777} {
		enc := voice.AppendULEB128(nil, v)
		got, n, err := voice.ReadULEB128(enc)
		if err != nil || n != len(enc) || got != v {
			t.Fatalf("ULEB128(%d): got (%d, %d, %v), enc=%x", v, got, n, err, enc)
		}
	}

	if !voice.IsDAVEFrame([]byte{0x01, 0x02, 0xFA, 0xFA}) {
		t.Fatal("expected IsDAVEFrame true for 0xFAFA suffix")
	}
	if voice.IsDAVEFrame([]byte{0x01, 0x02, 0xFA, 0xFB}) {
		t.Fatal("expected IsDAVEFrame false for non-DAVE suffix")
	}
}

func TestAES256GCMRTPCipherWithExtensionsAndPadding(t *testing.T) {
	t.Parallel()

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	cipher, err := voice.NewAES256GCMRTPCipher(key)
	if err != nil {
		t.Fatalf("NewAES256GCMRTPCipher: %v", err)
	}

	// Build packet WITH RTP header extension bit (X=1) + padding bit (P=1) + 1 CSRC,
	// simulating Discord server-to-client packets containing RFC 5285 / audio level extensions.
	hdrPlus := make([]byte, 12+4+4) // base 12 + 1 CSRC (4) + 1 ext header (4)
	hdrPlus[0] = 0x80 | 0x20 | 0x10 | 0x01
	hdrPlus[1] = voice.RTPPayloadTypeOpus
	binary.BigEndian.PutUint16(hdrPlus[2:4], 77)
	binary.BigEndian.PutUint32(hdrPlus[4:8], 9600)
	binary.BigEndian.PutUint32(hdrPlus[8:12], 4242)
	binary.BigEndian.PutUint32(hdrPlus[12:16], 9999) // CSRC[0]
	binary.BigEndian.PutUint16(hdrPlus[16:18], 0xBEDE)
	binary.BigEndian.PutUint16(hdrPlus[18:20], 1) // 1 word (4 bytes) encrypted extension payload

	extData := []byte{0x10, 0x22, 0x00, 0x00}
	opusPlain := []byte{0xAA, 0xBB, 0xCC, 0xDD}
	padBytes := []byte{0x00, 0x00, 0x03} // 3 bytes RFC 3550 padding
	innerPlain := append(append(append([]byte(nil), extData...), opusPlain...), padBytes...)

	var aeadInput [12]byte
	_ = aeadInput
	// Verify standard 12-byte header SealRTP/OpenRTP roundtrip.
	h12 := voice.NewOpusRTPHeader(77, 9600, 4242).Encode()
	sealedSimple, err := cipher.SealRTP(nil, h12, []byte("simple-opus"), 5)
	if err != nil {
		t.Fatalf("SealRTP: %v", err)
	}
	openedSimple, err := cipher.OpenRTP(sealedSimple)
	if err != nil {
		t.Fatalf("OpenRTP simple: %v", err)
	}
	if string(openedSimple.Payload) != "simple-opus" || openedSimple.SSRC != binary.BigEndian.Uint32(h12[8:12]) {
		t.Fatalf("openedSimple = %+v", openedSimple)
	}

	// Now construct full extended header + padding test packet using Go's GCM directly via a second seal helper.
	pkt := buildCustomRTPTestPacket(t, key, hdrPlus, innerPlain, 99)
	opened, err := cipher.OpenRTP(pkt)
	if err != nil {
		t.Fatalf("OpenRTP extended+padded: %v", err)
	}
	if !bytes.Equal(opened.Payload, opusPlain) || opened.Sequence != 77 || opened.Timestamp != 9600 || opened.SSRC != 4242 {
		t.Fatalf("opened extended = %+v, want payload %x", opened, opusPlain)
	}
}

func buildCustomRTPTestPacket(t *testing.T, key, unencryptedHeader, plaintext []byte, nonce uint32) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithNonceSize(block, 12)
	if err != nil {
		t.Fatal(err)
	}
	var iv [12]byte
	binary.BigEndian.PutUint32(iv[0:4], nonce)

	out := make([]byte, 0, len(unencryptedHeader)+len(plaintext)+aead.Overhead()+4)
	out = append(out, unencryptedHeader...)
	out = aead.Seal(out, iv[:], plaintext, unencryptedHeader)
	out = binary.BigEndian.AppendUint32(out, nonce)
	return out
}

func TestDAVECoordinatorLifecycleAndRecovery(t *testing.T) {
	t.Parallel()

	eng := &mockDAVEEngine{
		maxVer:     1,
		canEncrypt: false,
		decryptErr: errors.New("bad key"),
	}
	coord, kp, err := voice.NewDAVECoordinator(1, 100, 200, eng, 2)
	if err != nil {
		t.Fatalf("NewDAVECoordinator: %v", err)
	}
	if string(kp) != "kp-1" {
		t.Fatalf("initial key package = %q, want kp-1", kp)
	}

	// Before transition executes, CanEncrypt=false drops non-silence frames to prevent cleartext leaks.
	if enc, send, err := coord.Encrypt([]byte("opus")); err != nil || send || enc != nil {
		t.Fatalf("Encrypt before ready = (%v, %v, %v), want drop", enc, send, err)
	}
	// Silence frames always pass through untouched.
	if enc, send, err := coord.Encrypt(voice.OpusSilenceFrame); err != nil || !send || !bytes.Equal(enc, voice.OpusSilenceFrame) {
		t.Fatalf("Encrypt silence = (%v, %v, %v)", enc, send, err)
	}

	// External sender -> proposals -> announce commit -> execute transition.
	if err := coord.OnExternalSender([]byte("ext-1")); err != nil {
		t.Fatalf("OnExternalSender: %v", err)
	}
	propOut, err := coord.OnProposals([]byte{0x01, 'p', 'r', 'o', 'p'}, []snowflake.ID{300})
	if err != nil || string(propOut.CommitWelcome) != "commit-welcome" {
		t.Fatalf("OnProposals = (%+v, %v)", propOut, err)
	}
	commitFrame := make([]byte, 2+len("good-commit"))
	binary.BigEndian.PutUint16(commitFrame[0:2], 7)
	copy(commitFrame[2:], "good-commit")
	comOut, err := coord.OnAnnounceCommit(commitFrame)
	if err != nil || comOut.TransitionReady == nil || *comOut.TransitionReady != 7 {
		t.Fatalf("OnAnnounceCommit = (%+v, %v)", comOut, err)
	}

	eng.canEncrypt = true
	if executed, err := coord.ExecuteTransition(7); err != nil || !executed {
		t.Fatalf("ExecuteTransition(7) = (%v, %v)", executed, err)
	}

	enc, send, err := coord.Encrypt([]byte("hello"))
	if err != nil || !send || string(enc) != "dave:hello" {
		t.Fatalf("Encrypt after transition = (%q, %v, %v)", enc, send, err)
	}

	// Simulate > failureTolerance (2) consecutive decrypt failures -> auto-recovery InvalidTransition + KeyPackage!
	for i := range 2 {
		_, ok, recOut, err := coord.Decrypt(300, []byte{0x01, 0xFA, 0xFA})
		if ok || err != nil || recOut.InvalidTransition != nil {
			t.Fatalf("failure %d unexpected recovery: ok=%v out=%+v err=%v", i, ok, recOut, err)
		}
	}
	_, ok, recOut, err := coord.Decrypt(300, []byte{0x01, 0xFA, 0xFA})
	if ok || err != nil || recOut.InvalidTransition == nil || *recOut.InvalidTransition != 7 || string(recOut.KeyPackage) != "kp-2" {
		t.Fatalf("expected invalid-transition recovery on 3rd failure, got ok=%v out=%+v err=%v", ok, recOut, err)
	}
}

type mockDAVEEngine struct {
	mu          sync.Mutex
	maxVer      int
	reinitCount int
	ready       bool
	canEncrypt  bool
	decryptErr  error
}

func (m *mockDAVEEngine) MaxProtocolVersion() int { return m.maxVer }
func (m *mockDAVEEngine) Reinit(protocolVersion int, _, _ snowflake.ID) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reinitCount++
	m.ready = true
	return []byte("kp-" + string(rune('0'+m.reinitCount))), nil
}
func (m *mockDAVEEngine) Reset() error                     { return nil }
func (m *mockDAVEEngine) Ready() bool                      { return m.ready }
func (m *mockDAVEEngine) CanEncrypt() bool                 { return m.canEncrypt }
func (m *mockDAVEEngine) CanPassthrough(snowflake.ID) bool { return false }
func (m *mockDAVEEngine) SetPassthroughMode(bool, int)     {}
func (m *mockDAVEEngine) SetExternalSender([]byte) error   { return nil }
func (m *mockDAVEEngine) ProcessProposals(uint8, []byte, []snowflake.ID) ([]byte, []byte, error) {
	return []byte("commit-"), []byte("welcome"), nil
}
func (m *mockDAVEEngine) ProcessCommit(b []byte) error {
	if string(b) != "good-commit" {
		return errors.New("invalid commit")
	}
	return nil
}
func (m *mockDAVEEngine) ProcessWelcome([]byte, []snowflake.ID) error { return nil }
func (m *mockDAVEEngine) PrepareTransition(uint16, int) error         { return nil }
func (m *mockDAVEEngine) ExecuteTransition(uint16) (bool, error)      { return true, nil }
func (m *mockDAVEEngine) EncryptAudio(opus []byte) ([]byte, error) {
	return append([]byte("dave:"), opus...), nil
}
func (m *mockDAVEEngine) DecryptAudio(_ snowflake.ID, frame []byte) ([]byte, error) {
	if m.decryptErr != nil {
		return nil, m.decryptErr
	}
	return bytes.TrimPrefix(frame, []byte("dave:")), nil
}

func TestVoiceConnectionEndToEndHandshakeAndAudio(t *testing.T) {
	t.Parallel()

	// Spin up loopback UDP socket acting as Discord's voice media server.
	udpServer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpServer.Close()

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	serverCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatalf("NewAES256GCMRTPCipher: %v", err)
	}

	gotOpusFromClient := make(chan []byte, 1)
	clientAddrCh := make(chan *net.UDPAddr, 1)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := udpServer.ReadFromUDP(buf)
			if err != nil {
				return
			}
			pkt := buf[:n]
			// Check UDP IP Discovery request (len 74, type 1).
			if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(pkt[0:2]) == 1 {
				var resp [voice.IPDiscoveryPacketSize]byte
				binary.BigEndian.PutUint16(resp[0:2], 2)
				binary.BigEndian.PutUint16(resp[2:4], 70)
				binary.BigEndian.PutUint32(resp[4:8], binary.BigEndian.Uint32(pkt[4:8]))
				copy(resp[8:72], addr.IP.String())
				binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
				_, _ = udpServer.WriteToUDP(resp[:], addr)
				select {
				case clientAddrCh <- addr:
				default:
				}
				continue
			}
			// Ignore 8-byte keepalives; decrypt real RTP Opus packets.
			if n > 12 && (pkt[0]>>6) == 2 {
				opened, err := serverCipher.OpenRTP(pkt)
				if err == nil {
					select {
					case gotOpusFromClient <- opened.Payload:
					default:
					}
				}
			}
		}
	}()

	udpAddr := udpServer.LocalAddr().(*net.UDPAddr)
	speakingSeen := make(chan voice.SpeakingData, 1)
	wsConnCh := make(chan *websocket.Conn, 1)

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "8" {
			t.Errorf("voice v = %q, want 8", r.URL.Query().Get("v"))
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		wsConnCh <- conn

		ctx := r.Context()
		// 1. Send Hello.
		helloRaw, _ := jsonv2.Marshal(map[string]any{
			"op": voice.OpHello,
			"d":  map[string]any{"heartbeat_interval": 2000},
		})
		_ = conn.Write(ctx, websocket.MessageText, helloRaw)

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
				readyRaw, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  5555,
						"ip":    "127.0.0.1",
						"port":  udpAddr.Port,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, readyRaw)

			case voice.OpSelectProtocol:
				var sel voice.SelectProtocolData
				_ = jsonv2.Unmarshal(pkt.Data, &sel)
				if sel.Data.Mode != voice.EncryptionAEADAES256GCMRTPSize {
					t.Errorf("selected mode = %q, want aead_aes256_gcm_rtpsize", sel.Data.Mode)
				}
				descRaw, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(secretKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, descRaw)

			case voice.OpSpeaking:
				var sp voice.SpeakingData
				_ = jsonv2.Unmarshal(pkt.Data, &sp)
				select {
				case speakingSeen <- sp:
				default:
				}
			}
		}
	}))
	defer wsSrv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:   10,
		ChannelID: 20,
		UserID:    30,
		SessionID: "vsess",
		Token:     "vtok",
		Endpoint:  "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
	})

	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("vc.Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	if vc.Status() != voice.StatusReady {
		t.Fatalf("Status = %v, want Ready", vc.Status())
	}

	if err := vc.SetSpeaking(ctx, voice.SpeakingMicrophone); err != nil {
		t.Fatalf("SetSpeaking: %v", err)
	}
	select {
	case sp := <-speakingSeen:
		if sp.SSRC != 5555 || sp.Speaking != voice.SpeakingMicrophone {
			t.Fatalf("unexpected SpeakingData: %+v", sp)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for OpSpeaking")
	}

	// Outgoing audio -> UDP encrypted -> decrypted by server.
	testOpus := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	if err := vc.SendOpus(testOpus); err != nil {
		t.Fatalf("SendOpus: %v", err)
	}
	select {
	case got := <-gotOpusFromClient:
		if !bytes.Equal(got, testOpus) {
			t.Fatalf("server decrypted %x, want %x", got, testOpus)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for client encrypted UDP opus")
	}

	// Server announces remote speaker SSRC 7777 -> user 9999, then sends encrypted RTP audio back.
	srvWS := <-wsConnCh
	remoteSpRaw, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpSpeaking,
		"d":  map[string]any{"user_id": "9999", "ssrc": 7777, "speaking": 1},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, remoteSpRaw)

	clientUDPAddr := <-clientAddrCh
	remoteHdr := voice.NewOpusRTPHeader(12, 1920, 7777).Encode()
	remoteSealed, err := serverCipher.SealRTP(nil, remoteHdr, []byte("from-remote"), 1)
	if err != nil {
		t.Fatalf("server SealRTP: %v", err)
	}
	// Briefly yield so client's OpSpeaking updates ssrcToUser before UDP packet arrives.
	time.Sleep(15 * time.Millisecond)
	_, _ = udpServer.WriteToUDP(remoteSealed, clientUDPAddr)

	select {
	case rx := <-vc.Packets():
		if rx.SSRC != 7777 || rx.UserID != 9999 || string(rx.Opus) != "from-remote" {
			t.Fatalf("received packet = %+v", rx)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for incoming decrypted audio")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := jsonv2.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type mockVoiceNode struct {
	wsURL    string
	udpSrv   *net.UDPConn
	identCh  chan voice.IdentifyData
	opusCh   chan []byte
	closeAll func()
}

func startMockVoiceNode(t *testing.T, ssrc uint32) *mockVoiceNode {
	t.Helper()

	udpSrv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	serverCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatalf("NewAES256GCMRTPCipher: %v", err)
	}

	identCh := make(chan voice.IdentifyData, 8)
	opusCh := make(chan []byte, 8)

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
				if opened, err := serverCipher.OpenRTP(pkt); err == nil {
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
				descRaw, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(secretKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, descRaw)
			}
		}
	}))

	node := &mockVoiceNode{
		wsURL:   "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		udpSrv:  udpSrv,
		identCh: identCh,
		opusCh:  opusCh,
		closeAll: func() {
			wsSrv.Close()
			_ = udpSrv.Close()
		},
	}
	t.Cleanup(node.closeAll)
	return node
}

type captureWarnHandler struct {
	mu      sync.Mutex
	records []string
	notify  chan struct{}
}

func (h *captureWarnHandler) Enabled(_ context.Context, lvl slog.Level) bool {
	return lvl >= slog.LevelWarn
}

func (h *captureWarnHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Message)
	h.mu.Unlock()
	select {
	case h.notify <- struct{}{}:
	default:
	}
	return nil
}

func (h *captureWarnHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureWarnHandler) WithGroup(string) slog.Handler      { return h }

func TestVoiceConnectionUpdateServerAndSession(t *testing.T) {
	t.Parallel()

	node1 := startMockVoiceNode(t, 1111)
	node2 := startMockVoiceNode(t, 2222)

	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:   10,
		ChannelID: 20,
		UserID:    30,
		SessionID: "vsess-1",
		Token:     "vtok-1",
		Endpoint:  node1.wsURL,
	})
	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	<-node1.identCh
	if err := vc.SendOpus([]byte("audio-1")); err != nil {
		t.Fatalf("SendOpus(node1): %v", err)
	}
	select {
	case got := <-node1.opusCh:
		if string(got) != "audio-1" {
			t.Fatalf("node1 got %q, want audio-1", got)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for audio on node1")
	}

	// Moving channels within the same session_id updates ChannelID without dropping WS.
	if err := vc.UpdateSession(21, "vsess-1"); err != nil {
		t.Fatalf("UpdateSession(same): %v", err)
	}
	if vc.ChannelID() != 21 {
		t.Fatalf("ChannelID = %d, want 21", vc.ChannelID())
	}

	// Server migration dials node2 immediately with the updated token.
	if err := vc.UpdateServer(node2.wsURL, "vtok-2"); err != nil {
		t.Fatalf("UpdateServer: %v", err)
	}
	select {
	case id := <-node2.identCh:
		if id.Token != "vtok-2" || id.SessionID != "vsess-1" {
			t.Fatalf("node2 Identify = %+v, want token=vtok-2 session=vsess-1", id)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for node2 OpIdentify after UpdateServer")
	}
	if vc.Endpoint() != node2.wsURL {
		t.Fatalf("Endpoint = %q, want %q", vc.Endpoint(), node2.wsURL)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := vc.SendOpus([]byte("audio-2")); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	select {
	case got := <-node2.opusCh:
		if string(got) != "audio-2" {
			t.Fatalf("node2 got %q, want audio-2", got)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for audio on node2 after UpdateServer")
	}

	// Changing session_id triggers a fresh Identify carrying the new session_id.
	if err := vc.UpdateSession(22, "vsess-2"); err != nil {
		t.Fatalf("UpdateSession(new): %v", err)
	}
	select {
	case id := <-node2.identCh:
		if id.SessionID != "vsess-2" {
			t.Fatalf("second node2 Identify session = %q, want vsess-2", id.SessionID)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for Identify after UpdateSession")
	}
	if vc.ChannelID() != 22 || vc.SessionID() != "vsess-2" {
		t.Fatalf("post-update identifiers = (ch=%d, sess=%q)", vc.ChannelID(), vc.SessionID())
	}
}

func TestVoiceConnectionUDPReadErrorTriggersLoggedReconnect(t *testing.T) {
	t.Parallel()

	startUDP := func(ssrc uint32) (*net.UDPConn, []byte, chan []byte) {
		srv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
		if err != nil {
			t.Fatalf("ListenUDP: %v", err)
		}
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			t.Fatalf("rand.Read: %v", err)
		}
		sc, err := voice.NewAES256GCMRTPCipher(key)
		if err != nil {
			t.Fatalf("NewAES256GCMRTPCipher: %v", err)
		}
		opusCh := make(chan []byte, 4)
		go func() {
			buf := make([]byte, 2048)
			for {
				n, addr, err := srv.ReadFromUDP(buf)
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
					_, _ = srv.WriteToUDP(resp[:], addr)
					continue
				}
				if n > 12 && (pkt[0]>>6) == 2 {
					if opened, err := sc.OpenRTP(pkt); err == nil {
						select {
						case opusCh <- opened.Payload:
						default:
						}
					}
				}
			}
		}()
		return srv, key, opusCh
	}

	udpSrv1, key1, opus1 := startUDP(1010)
	defer udpSrv1.Close()
	udpSrv2, key2, opus2 := startUDP(2020)
	defer udpSrv2.Close()

	var identCount atomic.Int32
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		hello, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHello, "d": map[string]any{"heartbeat_interval": 2000}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		var activeKey []byte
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
				n := identCount.Add(1)
				var ssrc uint32 = 1010
				port := udpSrv1.LocalAddr().(*net.UDPAddr).Port
				activeKey = key1
				if n >= 2 {
					ssrc = 2020
					port = udpSrv2.LocalAddr().(*net.UDPAddr).Port
					activeKey = key2
				}
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  ssrc,
						"ip":    "127.0.0.1",
						"port":  port,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				descRaw, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(activeKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, descRaw)
			}
		}
	}))
	defer wsSrv.Close()

	warnHandler := &captureWarnHandler{notify: make(chan struct{}, 8)}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:   10,
		ChannelID: 20,
		UserID:    30,
		SessionID: "vsess",
		Token:     "vtok",
		Endpoint:  "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		Logger:    slog.New(warnHandler),
	})
	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	if err := vc.SendOpus([]byte("udp-ok-1")); err != nil {
		t.Fatalf("SendOpus initial: %v", err)
	}
	select {
	case got := <-opus1:
		if string(got) != "udp-ok-1" {
			t.Fatalf("udpSrv1 got %q", got)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for initial opus")
	}

	// Closing udpSrv1 and writing probes generates ICMP ECONNREFUSED on udpReadLoop.
	_ = udpSrv1.Close()
	probeTicker := time.NewTicker(15 * time.Millisecond)
	defer probeTicker.Stop()
probeLoop:
	for {
		_ = vc.SendOpus([]byte("probe"))
		select {
		case <-warnHandler.notify:
			break probeLoop
		case <-probeTicker.C:
		case <-ctx.Done():
			t.Fatal("timed out waiting for Warn log after UDP socket failure")
		}
	}

	warnHandler.mu.Lock()
	logged := strings.Join(warnHandler.records, "; ")
	warnHandler.mu.Unlock()
	if !strings.Contains(logged, "UDP read error") {
		t.Fatalf("expected UDP read error warn log, got %q", logged)
	}

	// Reconnect opens udpSrv2 after fresh OpIdentify (#2).
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if identCount.Load() >= 2 && vc.SendOpus([]byte("udp-recovered-2")) == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	select {
	case got := <-opus2:
		if string(got) != "udp-recovered-2" {
			t.Fatalf("udpSrv2 got %q, want udp-recovered-2", got)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for recovered audio on udpSrv2")
	}
}
