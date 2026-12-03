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
	"github.com/discordgox/discordgox/option"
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
	mu           sync.Mutex
	maxVer       int
	reinitCount  int
	closeCount   int
	addedUsers   []snowflake.ID
	removedUsers []snowflake.ID
	assignedSSRC map[uint32]uint8
	decryptCalls atomic.Int32
	ready        bool
	canEncrypt   bool
	decryptErr   error
}

func (m *mockDAVEEngine) MaxProtocolVersion() int { return m.maxVer }
func (m *mockDAVEEngine) Reinit(protocolVersion int, _, _ snowflake.ID) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reinitCount++
	m.ready = true
	return []byte("kp-" + string(rune('0'+m.reinitCount))), nil
}
func (m *mockDAVEEngine) Reset() error { return nil }
func (m *mockDAVEEngine) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeCount++
	return nil
}
func (m *mockDAVEEngine) Ready() bool                      { return m.ready }
func (m *mockDAVEEngine) CanEncrypt() bool                 { return m.canEncrypt }
func (m *mockDAVEEngine) CanPassthrough(snowflake.ID) bool { return false }
func (m *mockDAVEEngine) SetPassthroughMode(bool, int)     {}
func (m *mockDAVEEngine) SetExternalSender([]byte) error   { return nil }
func (m *mockDAVEEngine) AddUser(userID snowflake.ID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.addedUsers = append(m.addedUsers, userID)
	return nil
}
func (m *mockDAVEEngine) RemoveUser(userID snowflake.ID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removedUsers = append(m.removedUsers, userID)
}
func (m *mockDAVEEngine) AssignSSRCToCodec(ssrc uint32, codec uint8) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.assignedSSRC == nil {
		m.assignedSSRC = make(map[uint32]uint8)
	}
	m.assignedSSRC[ssrc] = codec
	return nil
}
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
	m.decryptCalls.Add(1)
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

func TestDAVEEngineLifecycleAndSSRCHooks(t *testing.T) {
	t.Parallel()

	udpServer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpServer.Close()

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, 128)
		for {
			n, addr, err := udpServer.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(buf[0:2]) == 1 {
				var resp [voice.IPDiscoveryPacketSize]byte
				binary.BigEndian.PutUint16(resp[0:2], 2)
				binary.BigEndian.PutUint16(resp[2:4], 70)
				copy(resp[4:8], buf[4:8])
				copy(resp[8:72], addr.IP.String())
				binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
				_, _ = udpServer.WriteToUDP(resp[:], addr)
			}
		}
	}()

	udpPort := udpServer.LocalAddr().(*net.UDPAddr).Port
	wsConnCh := make(chan *websocket.Conn, 1)
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		wsConnCh <- conn

		ctx := r.Context()
		hello, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHello, "d": map[string]any{"heartbeat_interval": 2000}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		for {
			msgType, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if msgType != websocket.MessageText {
				continue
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
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  5555,
						"ip":    "127.0.0.1",
						"port":  udpPort,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:                voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey:           voice.SecretKey(secretKey),
						DaveProtocolVersion: 1,
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			}
		}
	}))
	defer wsSrv.Close()

	eng := &mockDAVEEngine{maxVer: 1, canEncrypt: true}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:    10,
		ChannelID:  20,
		UserID:     30,
		SessionID:  "vsess",
		Token:      "vtok",
		Endpoint:   "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		DAVEEngine: eng,
	})
	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	srvWS := <-wsConnCh
	ccRaw, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpClientsConnect,
		"d":  map[string]any{"user_ids": []string{"400", "401"}},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, ccRaw)

	spRaw, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpSpeaking,
		"d":  map[string]any{"user_id": "400", "ssrc": 7788, "speaking": 1},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, spRaw)

	dcRaw, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpClientDisconnect,
		"d":  map[string]any{"user_id": "401"},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, dcRaw)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		eng.mu.Lock()
		done := len(eng.addedUsers) >= 2 && eng.assignedSSRC[7788] == voice.DAVECodecOpus && eng.assignedSSRC[5555] == voice.DAVECodecOpus && len(eng.removedUsers) >= 1
		eng.mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	_ = vc.Close(context.Background())

	eng.mu.Lock()
	defer eng.mu.Unlock()
	if eng.closeCount != 1 {
		t.Fatalf("DAVEEngine.Close count = %d, want 1", eng.closeCount)
	}
	if len(eng.addedUsers) < 2 || eng.addedUsers[0] != 400 || eng.addedUsers[1] != 401 {
		t.Fatalf("AddUser calls = %v, want [400 401]", eng.addedUsers)
	}
	if eng.assignedSSRC[7788] != voice.DAVECodecOpus || eng.assignedSSRC[5555] != voice.DAVECodecOpus {
		t.Fatalf("AssignSSRCToCodec calls = %v, want SSRC 5555 & 7788 -> DAVECodecOpus", eng.assignedSSRC)
	}
	if len(eng.removedUsers) != 1 || eng.removedUsers[0] != 401 {
		t.Fatalf("RemoveUser calls = %v, want [401]", eng.removedUsers)
	}
}

func TestVoiceUnknownSSRCDoesNotTriggerDAVERecovery(t *testing.T) {
	t.Parallel()

	udpServer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpServer.Close()

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	srvCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatal(err)
	}

	clientAddrCh := make(chan *net.UDPAddr, 1)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := udpServer.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n == voice.IPDiscoveryPacketSize && binary.BigEndian.Uint16(buf[0:2]) == 1 {
				var resp [voice.IPDiscoveryPacketSize]byte
				binary.BigEndian.PutUint16(resp[0:2], 2)
				binary.BigEndian.PutUint16(resp[2:4], 70)
				copy(resp[4:8], buf[4:8])
				copy(resp[8:72], addr.IP.String())
				binary.BigEndian.PutUint16(resp[72:74], uint16(addr.Port))
				_, _ = udpServer.WriteToUDP(resp[:], addr)
				select {
				case clientAddrCh <- addr:
				default:
				}
			}
		}
	}()

	udpPort := udpServer.LocalAddr().(*net.UDPAddr).Port
	wsConnCh := make(chan *websocket.Conn, 1)
	var invalidTransitionCount atomic.Int32
	transitionReadyCh := make(chan uint16, 1)

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		wsConnCh <- conn

		ctx := r.Context()
		hello, _ := jsonv2.Marshal(map[string]any{"op": voice.OpHello, "d": map[string]any{"heartbeat_interval": 2000}})
		_ = conn.Write(ctx, websocket.MessageText, hello)

		for {
			msgType, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if msgType != websocket.MessageText {
				continue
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
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  5555,
						"ip":    "127.0.0.1",
						"port":  udpPort,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:                voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey:           voice.SecretKey(secretKey),
						DaveProtocolVersion: 1,
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			case voice.OpDaveTransitionReady:
				var tr voice.DaveTransitionReadyData
				if err := jsonv2.Unmarshal(pkt.Data, &tr); err == nil {
					select {
					case transitionReadyCh <- tr.TransitionID:
					default:
					}
				}
			case voice.OpDaveMLSInvalidCommitWelcome:
				invalidTransitionCount.Add(1)
			}
		}
	}))
	defer wsSrv.Close()

	eng := &mockDAVEEngine{
		maxVer:     1,
		canEncrypt: true,
		decryptErr: errors.New("corrupted key"),
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:              10,
		ChannelID:            20,
		UserID:               30,
		SessionID:            "vsess",
		Token:                "vtok",
		Endpoint:             "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		DAVEEngine:           eng,
		DAVEFailureTolerance: 2,
	})
	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	srvWS := <-wsConnCh
	// Prepare and execute transition 7 so lastTransitionID is populated on DAVECoordinator.
	prep, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpDavePrepareTransition,
		"d":  map[string]any{"transition_id": 7, "protocol_version": 1},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, prep)
	<-transitionReadyCh

	execMsg, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpDaveExecuteTransition,
		"d":  map[string]any{"transition_id": 7},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, execMsg)

	// Send 100 RTP packets carrying DAVE magic marker from an unmapped SSRC (88888).
	clientAddr := <-clientAddrCh
	for i := range 100 {
		hdr := voice.NewOpusRTPHeader(uint16(i+1), uint32((i+1)*960), 88888).Encode()
		davePayload := []byte{0x01, 0x02, 0xFA, 0xFA}
		pkt, err := srvCipher.SealRTP(nil, hdr, davePayload, uint32(i+1))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = udpServer.WriteToUDP(pkt, clientAddr)
	}

	// Ensure mapped SSRC packets still arrive once OpSpeaking maps SSRC 99999.
	eng.mu.Lock()
	eng.decryptErr = nil
	eng.mu.Unlock()
	spRaw, _ := jsonv2.Marshal(map[string]any{
		"op": voice.OpSpeaking,
		"d":  map[string]any{"user_id": "999", "ssrc": 99999, "speaking": 1},
	})
	_ = srvWS.Write(ctx, websocket.MessageText, spRaw)
	time.Sleep(25 * time.Millisecond)

	hdrKnown := voice.NewOpusRTPHeader(200, 192000, 99999).Encode()
	pktKnown, err := srvCipher.SealRTP(nil, hdrKnown, []byte("dave:hello"), 200)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = udpServer.WriteToUDP(pktKnown, clientAddr)

	select {
	case rx := <-vc.Packets():
		if rx.UserID != 999 || string(rx.Opus) != "hello" {
			t.Fatalf("unexpected mapped audio packet: %+v", rx)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for mapped SSRC audio after unmapped burst")
	}

	if invalidTransitionCount.Load() != 0 {
		t.Fatalf("unmapped SSRC triggered %d OpDaveMLSInvalidCommitWelcome messages, want 0", invalidTransitionCount.Load())
	}
	if calls := eng.decryptCalls.Load(); calls != 1 {
		t.Fatalf("DecryptAudio calls = %d, want 1 (only mapped SSRC)", calls)
	}
}

func TestVoiceReconnectBackoffResetsAfterReady(t *testing.T) {
	t.Parallel()

	udpServer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpServer.Close()

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		t.Fatal(err)
	}
	srvCipher, err := voice.NewAES256GCMRTPCipher(secretKey)
	if err != nil {
		t.Fatal(err)
	}
	readyPingCh := make(chan struct{}, 8)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, err := udpServer.ReadFromUDP(buf)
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
				_, _ = udpServer.WriteToUDP(resp[:], addr)
				continue
			}
			if n > 12 && (pkt[0]>>6) == 2 {
				if _, err := srvCipher.OpenRTP(pkt); err == nil {
					select {
					case readyPingCh <- struct{}{}:
					default:
					}
				}
			}
		}
	}()

	udpPort := udpServer.LocalAddr().(*net.UDPAddr).Port
	var identCount atomic.Int32
	wsConns := make(chan *websocket.Conn, 8)

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		select {
		case wsConns <- conn:
		default:
		}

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
				identCount.Add(1)
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  5555,
						"ip":    "127.0.0.1",
						"port":  udpPort,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:      voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey: voice.SecretKey(secretKey),
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
			}
		}
	}))
	defer wsSrv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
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
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	start := time.Now()
	// Trigger 3 disconnect/reconnect cycles after reaching StatusReady.
	// With wasReady resetting attempt=0, each reconnect waits base 1s (~3s total).
	// Without reset, 3 cycles would grow exponentially to 1s + 2s + 4s = 7s.
	for cycle := range 3 {
		for vc.SendOpus([]byte("ping")) != nil {
			if ctx.Err() != nil {
				t.Fatalf("timeout before ready on cycle %d", cycle)
			}
			time.Sleep(10 * time.Millisecond)
		}
		select {
		case <-readyPingCh:
		case <-ctx.Done():
			t.Fatalf("timeout waiting for UDP ping on cycle %d", cycle)
		}
		conn := <-wsConns
		_ = conn.Close(websocket.StatusServiceRestart, "forced drop")

		targetIdent := int32(cycle + 2)
		for identCount.Load() < targetIdent {
			if ctx.Err() != nil {
				t.Fatalf("timeout waiting for reconnect #%d", targetIdent)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	if elapsed := time.Since(start); elapsed >= 5500*time.Millisecond {
		t.Fatalf("3 post-ready reconnect cycles took %v, expected < 5.5s (backoff should reset after Ready)", elapsed)
	}
}

type noopDAVEBufferEngine struct{}

func (noopDAVEBufferEngine) MaxProtocolVersion() int { return 1 }
func (noopDAVEBufferEngine) Reinit(int, snowflake.ID, snowflake.ID) ([]byte, error) {
	return nil, nil
}
func (noopDAVEBufferEngine) Reset() error                          { return nil }
func (noopDAVEBufferEngine) Close() error                          { return nil }
func (noopDAVEBufferEngine) Ready() bool                           { return true }
func (noopDAVEBufferEngine) CanEncrypt() bool                      { return true }
func (noopDAVEBufferEngine) CanPassthrough(snowflake.ID) bool      { return false }
func (noopDAVEBufferEngine) SetPassthroughMode(bool, int)          {}
func (noopDAVEBufferEngine) SetExternalSender([]byte) error        { return nil }
func (noopDAVEBufferEngine) AddUser(snowflake.ID) error            { return nil }
func (noopDAVEBufferEngine) RemoveUser(snowflake.ID)               {}
func (noopDAVEBufferEngine) AssignSSRCToCodec(uint32, uint8) error { return nil }
func (noopDAVEBufferEngine) ProcessProposals(uint8, []byte, []snowflake.ID) ([]byte, []byte, error) {
	return nil, nil, nil
}
func (noopDAVEBufferEngine) ProcessCommit([]byte) error                  { return nil }
func (noopDAVEBufferEngine) ProcessWelcome([]byte, []snowflake.ID) error { return nil }
func (noopDAVEBufferEngine) PrepareTransition(uint16, int) error         { return nil }
func (noopDAVEBufferEngine) ExecuteTransition(uint16) (bool, error)      { return true, nil }
func (noopDAVEBufferEngine) EncryptAudio(opus []byte) ([]byte, error)    { return opus, nil }
func (noopDAVEBufferEngine) DecryptAudio(_ snowflake.ID, b []byte) ([]byte, error) {
	return b, nil
}
func (noopDAVEBufferEngine) EncryptAudioTo(dst, opus []byte) ([]byte, error) {
	return append(dst[:0], opus...), nil
}
func (noopDAVEBufferEngine) DecryptAudioTo(dst []byte, _ snowflake.ID, frame []byte) ([]byte, error) {
	return append(dst[:0], frame...), nil
}

func TestDAVECoordinatorBufferEngineZeroAlloc(t *testing.T) {
	coord, _, err := voice.NewDAVECoordinator(1, 100, 200, noopDAVEBufferEngine{}, 36)
	if err != nil {
		t.Fatal(err)
	}
	opus := []byte{0x01, 0x02, 0x03, 0x04}
	encBuf := make([]byte, 0, 128)
	decBuf := make([]byte, 0, 128)

	allocs := testing.AllocsPerRun(100, func() {
		enc, send, eerr := coord.EncryptTo(encBuf[:0], opus)
		if eerr != nil || !send {
			t.Fatalf("EncryptTo: send=%v err=%v", send, eerr)
		}
		encBuf = enc
		plain, ok, _, derr := coord.DecryptTo(decBuf[:0], 300, enc)
		if derr != nil || !ok {
			t.Fatalf("DecryptTo: ok=%v err=%v", ok, derr)
		}
		decBuf = plain
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op with DAVEBufferEngine, got %v", allocs)
	}
}

func BenchmarkDAVECoordinatorBufferEngine(b *testing.B) {
	coord, _, err := voice.NewDAVECoordinator(1, 100, 200, noopDAVEBufferEngine{}, 36)
	if err != nil {
		b.Fatal(err)
	}
	opus := make([]byte, 160)
	encBuf := make([]byte, 0, 256)
	decBuf := make([]byte, 0, 256)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		enc, send, eerr := coord.EncryptTo(encBuf[:0], opus)
		if eerr != nil || !send {
			b.Fatal(eerr)
		}
		encBuf = enc
		plain, ok, _, derr := coord.DecryptTo(decBuf[:0], 300, enc)
		if derr != nil || !ok {
			b.Fatal(derr)
		}
		decBuf = plain
	}
}

type trackingDAVEEngine struct {
	noopDAVEBufferEngine
	mu       sync.Mutex
	events   []string
	reinitKP []byte
}

func (e *trackingDAVEEngine) record(ev string) {
	e.mu.Lock()
	e.events = append(e.events, ev)
	e.mu.Unlock()
}

func (e *trackingDAVEEngine) Reinit(ver int, uid, cid snowflake.ID) ([]byte, error) {
	e.record("reinit")
	return append([]byte(nil), e.reinitKP...), nil
}

func (e *trackingDAVEEngine) AddUser(uid snowflake.ID) error {
	e.record("add:" + uid.String())
	return nil
}

func (e *trackingDAVEEngine) AssignSSRCToCodec(ssrc uint32, codec uint8) error {
	e.record("ssrc")
	return nil
}

func TestConnectionSuspendPausesReconnectUntilUpdateServer(t *testing.T) {
	t.Parallel()

	secretKey := make([]byte, 32)
	_, _ = rand.Read(secretKey)
	udpServer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer udpServer.Close()

	go func() {
		buf := make([]byte, 2048)
		for {
			n, addr, rerr := udpServer.ReadFromUDP(buf)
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
				_, _ = udpServer.WriteToUDP(resp[:], addr)
			}
		}
	}()

	udpPort := udpServer.LocalAddr().(*net.UDPAddr).Port
	var identCount atomic.Int32
	eng := &trackingDAVEEngine{reinitKP: []byte{0xAA}}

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
			case voice.OpIdentify:
				n := identCount.Add(1)
				ready, _ := jsonv2.Marshal(map[string]any{
					"op": voice.OpReady,
					"d": map[string]any{
						"ssrc":  5555,
						"ip":    "127.0.0.1",
						"port":  udpPort,
						"modes": []string{string(voice.EncryptionAEADAES256GCMRTPSize)},
					},
				})
				_ = conn.Write(ctx, websocket.MessageText, ready)
				_ = n
			case voice.OpSelectProtocol:
				sd, _ := jsonv2.Marshal(voice.VoicePacket{
					Op: voice.OpSessionDescription,
					Data: mustJSON(t, voice.SessionDescriptionData{
						Mode:                voice.EncryptionAEADAES256GCMRTPSize,
						SecretKey:           voice.SecretKey(secretKey),
						DaveProtocolVersion: 1,
					}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sd)
				// Also verify OpClientsConnect + OpSpeaking followed by mid-session OpDavePrepareEpoch(1)
				// re-syncs users and SSRCs after Reinit.
				cc, _ := jsonv2.Marshal(voice.VoicePacket{
					Op:   voice.OpClientsConnect,
					Data: mustJSON(t, voice.ClientsConnectData{UserIDs: []snowflake.ID{9001}}),
				})
				_ = conn.Write(ctx, websocket.MessageText, cc)
				sp, _ := jsonv2.Marshal(voice.VoicePacket{
					Op:   voice.OpSpeaking,
					Data: mustJSON(t, voice.SpeakingData{UserID: option.Some(snowflake.ID(9001)), SSRC: 7777}),
				})
				_ = conn.Write(ctx, websocket.MessageText, sp)
				ep, _ := jsonv2.Marshal(voice.VoicePacket{
					Op:   voice.OpDavePrepareEpoch,
					Data: mustJSON(t, voice.DavePrepareEpochData{Epoch: 1, ProtocolVersion: 1}),
				})
				_ = conn.Write(ctx, websocket.MessageText, ep)
			}
		}
	}))
	defer wsSrv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	vc := voice.NewConnection(voice.Config{
		GuildID:    10,
		ChannelID:  20,
		UserID:     30,
		SessionID:  "vsess",
		Token:      "vtok",
		Endpoint:   "ws" + strings.TrimPrefix(wsSrv.URL, "http"),
		DAVEEngine: eng,
	})
	if err := vc.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = vc.Close(context.Background()) }()

	// Wait briefly for mid-session PrepareEpoch(1) to trigger second reinit + resync.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		eng.mu.Lock()
		evs := strings.Join(eng.events, ",")
		eng.mu.Unlock()
		if strings.Count(evs, "reinit") >= 2 && strings.Count(evs, "add:9001") >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	eng.mu.Lock()
	evs := strings.Join(eng.events, ",")
	eng.mu.Unlock()
	if strings.Count(evs, "reinit") < 2 || strings.Count(evs, "add:9001") < 2 {
		t.Fatalf("expected PrepareEpoch(1) reinit to re-sync users/SSRCs, events=%q", evs)
	}

	if err := vc.Suspend(); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if identCount.Load() != 1 {
		t.Fatalf("identCount = %d after Suspend, want 1 (must pause reconnects while endpoint is empty)", identCount.Load())
	}

	if err := vc.UpdateServer("ws"+strings.TrimPrefix(wsSrv.URL, "http"), "vtok2"); err != nil {
		t.Fatalf("UpdateServer: %v", err)
	}
	for time.Now().Before(deadline) && identCount.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if identCount.Load() < 2 {
		t.Fatalf("expected UpdateServer after Suspend to reconnect (identCount=%d)", identCount.Load())
	}
}
