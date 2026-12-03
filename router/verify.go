// Package router implements parametric Discord interaction routing (Slash,
// Subcommand, Context Menu, Autocomplete, Button/Select/Modal custom_id patterns)
// and Ed25519-verified HTTP Webhook Interaction serving.
package router

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
)

const (
	// HeaderSignature carries the hex-encoded Ed25519 signature from Discord.
	HeaderSignature = "X-Signature-Ed25519"
	// HeaderTimestamp carries the signature timestamp string from Discord.
	HeaderTimestamp = "X-Signature-Timestamp"
	// DefaultMaxBodyBytes caps incoming HTTP webhook request bodies (4 MiB).
	DefaultMaxBodyBytes int64 = 4 << 20
)

var (
	// ErrInvalidPublicKey indicates the provided Discord application public key is malformed.
	ErrInvalidPublicKey = errors.New("router: invalid hex Ed25519 public key")
	// ErrMissingSignature indicates X-Signature-Ed25519 or X-Signature-Timestamp headers are absent.
	ErrMissingSignature = errors.New("router: missing signature headers")
	// ErrInvalidSignature indicates the Ed25519 signature did not verify against timestamp + body.
	ErrInvalidSignature = errors.New("router: invalid Ed25519 signature")
	// ErrBodyTooLarge indicates the webhook request body exceeded the configured limit.
	ErrBodyTooLarge = errors.New("router: webhook request body too large")
)

// ParsePublicKey decodes a 64-character hex Discord public key into an ed25519.PublicKey.
func ParsePublicKey(hexKey string) (ed25519.PublicKey, error) {
	cleaned := strings.TrimSpace(hexKey)
	raw, err := hex.DecodeString(cleaned)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, ErrInvalidPublicKey
	}
	return ed25519.PublicKey(raw), nil
}

func decodeSignatureHex(hexSig string, dst *[ed25519.SignatureSize]byte) bool {
	if len(hexSig) != ed25519.SignatureSize*2 {
		return false
	}
	_, err := hex.Decode(dst[:], []byte(hexSig))
	return err == nil
}

func verifyDecodedSignature(pubKey ed25519.PublicKey, timestamp string, body, sig []byte) bool {
	if len(pubKey) != ed25519.PublicKeySize || timestamp == "" || len(sig) != ed25519.SignatureSize {
		return false
	}
	msg := make([]byte, len(timestamp)+len(body))
	copy(msg, timestamp)
	copy(msg[len(timestamp):], body)
	return ed25519.Verify(pubKey, msg, sig)
}

// VerifySignature verifies Discord's Ed25519 signature over timestamp || body.
func VerifySignature(pubKey ed25519.PublicKey, timestamp string, body []byte, hexSig string) bool {
	if len(pubKey) != ed25519.PublicKeySize || timestamp == "" {
		return false
	}
	var sig [ed25519.SignatureSize]byte
	if !decodeSignatureHex(strings.TrimSpace(hexSig), &sig) {
		return false
	}
	return verifyDecodedSignature(pubKey, timestamp, body, sig[:])
}

// VerifyRequest reads and size-limits the request body, then verifies Discord's
// X-Signature-Ed25519 and X-Signature-Timestamp headers against pubKey.
func VerifyRequest(w http.ResponseWriter, r *http.Request, pubKey ed25519.PublicKey, maxBodyBytes int64) ([]byte, error) {
	if len(pubKey) != ed25519.PublicKeySize {
		return nil, ErrInvalidPublicKey
	}
	hexSig := strings.TrimSpace(r.Header.Get(HeaderSignature))
	ts := r.Header.Get(HeaderTimestamp)
	if hexSig == "" || ts == "" {
		return nil, ErrMissingSignature
	}
	var sig [ed25519.SignatureSize]byte
	if !decodeSignatureHex(hexSig, &sig) {
		return nil, ErrInvalidSignature
	}
	if maxBodyBytes <= 0 {
		maxBodyBytes = DefaultMaxBodyBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, ErrBodyTooLarge
		}
		return nil, err
	}

	if !verifyDecodedSignature(pubKey, ts, body, sig[:]) {
		return nil, ErrInvalidSignature
	}
	return body, nil
}
