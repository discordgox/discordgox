package oauth2

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// PKCEMethodS256 is the RFC 7636 SHA-256 code challenge transformation method.
const PKCEMethodS256 = "S256"

// PKCE holds an RFC 7636 code verifier paired with its derived code challenge.
type PKCE struct {
	Verifier  string
	Challenge string
	Method    string
}

// GeneratePKCE creates a cryptographically random 256-bit PKCE S256 verifier/challenge pair.
func GeneratePKCE() (PKCE, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return PKCE{}, err
	}
	verifier := base64.RawURLEncoding.EncodeToString(raw[:])
	return PKCE{
		Verifier:  verifier,
		Challenge: CodeChallengeS256(verifier),
		Method:    PKCEMethodS256,
	}, nil
}

// CodeChallengeS256 computes base64url(sha256(verifier)) without padding per RFC 7636.
func CodeChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// GenerateState generates a 256-bit cryptographically random CSRF state token.
func GenerateState() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
