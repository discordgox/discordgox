package voice

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

const (
	// IPDiscoveryPacketSize is the fixed 74-byte size of Discord Voice UDP IP Discovery frames.
	IPDiscoveryPacketSize = 74
	ipDiscoveryTypeReq    = 0x0001
	ipDiscoveryTypeResp   = 0x0002
	ipDiscoveryBodyLen    = 70
	unpaddedNonceLen      = 4
)

// BuildIPDiscoveryPacket constructs a 74-byte Discord UDP IP Discovery request for ssrc.
func BuildIPDiscoveryPacket(ssrc uint32) [IPDiscoveryPacketSize]byte {
	var pkt [IPDiscoveryPacketSize]byte
	binary.BigEndian.PutUint16(pkt[0:2], ipDiscoveryTypeReq)
	binary.BigEndian.PutUint16(pkt[2:4], ipDiscoveryBodyLen)
	binary.BigEndian.PutUint32(pkt[4:8], ssrc)
	return pkt
}

// ParseIPDiscoveryPacket validates and parses Discord's 74-byte UDP IP Discovery response.
func ParseIPDiscoveryPacket(pkt []byte) (ip string, port uint16, err error) {
	if len(pkt) != IPDiscoveryPacketSize {
		return "", 0, fmt.Errorf("voice: invalid IP discovery length %d, want %d", len(pkt), IPDiscoveryPacketSize)
	}
	if binary.BigEndian.Uint16(pkt[0:2]) != ipDiscoveryTypeResp {
		return "", 0, fmt.Errorf("voice: unexpected IP discovery type %d", binary.BigEndian.Uint16(pkt[0:2]))
	}
	rawIP := pkt[8:72]
	if nul := bytes.IndexByte(rawIP, 0); nul >= 0 {
		rawIP = rawIP[:nul]
	}
	addr, err := netip.ParseAddr(string(rawIP))
	if err != nil || !addr.IsValid() {
		return "", 0, fmt.Errorf("voice: malformed IP in discovery packet %q", string(rawIP))
	}
	port = binary.BigEndian.Uint16(pkt[72:74])
	return addr.String(), port, nil
}

// RTPHeader represents the 12-byte unencrypted RTP v2 fixed header used as AAD
// in Discord's `rtpsize` AEAD encryption modes.
type RTPHeader struct {
	VersionFlags byte
	PayloadType  byte
	Sequence     uint16
	Timestamp    uint32
	SSRC         uint32
}

// NewOpusRTPHeader constructs a standard RTP v2 header for an outgoing Opus frame.
func NewOpusRTPHeader(seq uint16, timestamp, ssrc uint32) RTPHeader {
	return RTPHeader{
		VersionFlags: 0x80, // Version=2, P=0, X=0, CC=0
		PayloadType:  RTPPayloadTypeOpus,
		Sequence:     seq,
		Timestamp:    timestamp,
		SSRC:         ssrc,
	}
}

// Encode serializes h into a stack-allocated 12-byte big-endian RTP header.
func (h RTPHeader) Encode() [12]byte {
	var out [12]byte
	out[0] = h.VersionFlags
	out[1] = h.PayloadType
	binary.BigEndian.PutUint16(out[2:4], h.Sequence)
	binary.BigEndian.PutUint32(out[4:8], h.Timestamp)
	binary.BigEndian.PutUint32(out[8:12], h.SSRC)
	return out
}

// RTPPacket holds a decrypted voice payload and its RTP metadata.
type RTPPacket struct {
	Sequence  uint16
	Timestamp uint32
	SSRC      uint32
	Payload   []byte
}

// PacketCipher abstracts RTP voice packet encryption and decryption.
type PacketCipher interface {
	Mode() EncryptionMode
	SealRTP(dst []byte, header [12]byte, payload []byte, nonce uint32) ([]byte, error)
	OpenRTP(pkt []byte) (RTPPacket, error)
}

// AES256GCMRTPCipher implements Discord's `aead_aes256_gcm_rtpsize` RTP transport cipher.
type AES256GCMRTPCipher struct {
	aead cipher.AEAD
}

// NewAES256GCMRTPCipher initializes AES-256-GCM AEAD from a 32-byte Discord voice secret_key.
func NewAES256GCMRTPCipher(secretKey []byte) (*AES256GCMRTPCipher, error) {
	if len(secretKey) != 32 {
		return nil, fmt.Errorf("voice: aead_aes256_gcm_rtpsize requires 32-byte key, got %d", len(secretKey))
	}
	block, err := aes.NewCipher(secretKey)
	if err != nil {
		return nil, fmt.Errorf("voice: init aes cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithNonceSize(block, 12)
	if err != nil {
		return nil, fmt.Errorf("voice: init gcm: %w", err)
	}
	return &AES256GCMRTPCipher{aead: aead}, nil
}

// Mode returns EncryptionAEADAES256GCMRTPSize.
func (c *AES256GCMRTPCipher) Mode() EncryptionMode {
	return EncryptionAEADAES256GCMRTPSize
}

// SealRTP encrypts payload with AAD=header and appends [header || ciphertext+tag || 4-byte nonce] to dst.
func (c *AES256GCMRTPCipher) SealRTP(dst []byte, header [12]byte, payload []byte, nonce uint32) ([]byte, error) {
	var iv [12]byte
	binary.BigEndian.PutUint32(iv[0:4], nonce)

	needed := 12 + len(payload) + c.aead.Overhead() + unpaddedNonceLen
	if cap(dst)-len(dst) < needed {
		grown := make([]byte, len(dst), len(dst)+needed)
		copy(grown, dst)
		dst = grown
	}

	dst = append(dst, header[:]...)
	dst = c.aead.Seal(dst, iv[:], payload, header[:])
	dst = binary.BigEndian.AppendUint32(dst, nonce)
	return dst, nil
}

// OpenRTP decrypts an incoming aead_aes256_gcm_rtpsize UDP packet, accounting
// for CSRC identifiers and stripping RTP header extensions and RFC 3550 padding.
func (c *AES256GCMRTPCipher) OpenRTP(pkt []byte) (RTPPacket, error) {
	minLen := 12 + c.aead.Overhead() + unpaddedNonceLen
	if len(pkt) < minLen {
		return RTPPacket{}, errors.New("voice: rtp packet too short")
	}
	if (pkt[0] >> 6) != 2 {
		return RTPPacket{}, fmt.Errorf("voice: unsupported RTP version %d", pkt[0]>>6)
	}

	hasPadding := (pkt[0] & 0x20) != 0
	hasExt := (pkt[0] & 0x10) != 0
	cc := int(pkt[0] & 0x0F)

	headerSize := 12 + 4*cc
	extOffset := headerSize
	if hasExt {
		headerSize += 4
	}
	if headerSize > len(pkt)-c.aead.Overhead()-unpaddedNonceLen {
		return RTPPacket{}, errors.New("voice: malformed RTP header length")
	}

	aad := pkt[:headerSize]
	ciphertext := pkt[headerSize : len(pkt)-unpaddedNonceLen]

	var iv [12]byte
	copy(iv[0:4], pkt[len(pkt)-unpaddedNonceLen:])

	plain, err := c.aead.Open(nil, iv[:], ciphertext, aad)
	if err != nil {
		return RTPPacket{}, err
	}

	if hasPadding {
		if len(plain) == 0 {
			return RTPPacket{}, errors.New("voice: padded RTP payload is empty")
		}
		padLen := int(plain[len(plain)-1])
		if padLen == 0 || padLen > len(plain) {
			return RTPPacket{}, errors.New("voice: invalid RTP padding length")
		}
		plain = plain[:len(plain)-padLen]
	}

	if hasExt {
		extWords := int(binary.BigEndian.Uint16(pkt[extOffset+2 : extOffset+4]))
		extBytes := 4 * extWords
		if extBytes > len(plain) {
			return RTPPacket{}, errors.New("voice: RTP extension length exceeds payload")
		}
		plain = plain[extBytes:]
	}

	return RTPPacket{
		Sequence:  binary.BigEndian.Uint16(pkt[2:4]),
		Timestamp: binary.BigEndian.Uint32(pkt[4:8]),
		SSRC:      binary.BigEndian.Uint32(pkt[8:12]),
		Payload:   plain,
	}, nil
}
