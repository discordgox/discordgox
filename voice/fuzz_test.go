package voice_test

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/discordgox/discord.go/voice"
)

func FuzzParseIPDiscoveryPacket(f *testing.F) {
	req := voice.BuildIPDiscoveryPacket(42)
	f.Add(req[:])

	var resp [voice.IPDiscoveryPacketSize]byte
	binary.BigEndian.PutUint16(resp[0:2], 0x0002)
	binary.BigEndian.PutUint16(resp[2:4], 70)
	binary.BigEndian.PutUint32(resp[4:8], 42)
	copy(resp[8:72], "198.51.100.7\x00")
	binary.BigEndian.PutUint16(resp[72:74], 50001)
	f.Add(resp[:])

	var noNull [voice.IPDiscoveryPacketSize]byte
	binary.BigEndian.PutUint16(noNull[0:2], 0x0002)
	binary.BigEndian.PutUint16(noNull[2:4], 70)
	for i := 8; i < 72; i++ {
		noNull[i] = '9'
	}
	f.Add(noNull[:])
	f.Add([]byte{0x00, 0x02})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, pkt []byte) {
		_, _, _ = voice.ParseIPDiscoveryPacket(pkt)
	})
}

func FuzzOpenRTP(f *testing.F) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	cipher, err := voice.NewAES256GCMRTPCipher(key)
	if err != nil {
		f.Fatalf("NewAES256GCMRTPCipher: %v", err)
	}

	hdr := voice.NewOpusRTPHeader(7, 960, 12345).Encode()
	valid, err := cipher.SealRTP(nil, hdr, []byte("opus-frame"), 99)
	if err != nil {
		f.Fatalf("SealRTP: %v", err)
	}
	f.Add(valid)
	f.Add(append([]byte{0x80}, make([]byte, 30)...))
	f.Add(append([]byte{0xB0}, make([]byte, 32)...)) // extension + padding bits set
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, pkt []byte) {
		_, _ = cipher.OpenRTP(pkt)
	})
}

func FuzzReadULEB128(f *testing.F) {
	for _, v := range []uint64{0, 1, 127, 128, 16384, math.MaxUint32, math.MaxUint64} {
		f.Add(voice.AppendULEB128(nil, v))
	}
	f.Add([]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01})
	f.Add([]byte{0xFF})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		val, n, err := voice.ReadULEB128(data)
		if err == nil {
			if n <= 0 || n > len(data) {
				t.Fatalf("invalid consumed count n=%d for len=%d (val=%d)", n, len(data), val)
			}
		}
	})
}

func FuzzParseServerBinaryFrame(f *testing.F) {
	f.Add(voice.BuildClientBinaryFrame(voice.OpDaveMLSProposals, []byte{1, 2, 3, 4}))
	f.Add([]byte{0x00, 0x05, byte(voice.OpDaveMLSExternalSender), 0xAA, 0xBB})
	f.Add([]byte{0x01})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, frame []byte) {
		_, _, _, _ = voice.ParseServerBinaryFrame(frame)
		_ = voice.IsDAVEFrame(frame)
	})
}
