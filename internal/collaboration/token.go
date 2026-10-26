// Package collaboration owns trip invitations and shared membership.
package collaboration

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func newToken() (string, []byte, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", nil, fmt.Errorf("generate invitation token: %w", err)
	}

	token := base64.RawURLEncoding.EncodeToString(secret[:])
	hash := sha256.Sum256([]byte(token))
	return token, hash[:], nil
}

func tokenHash(token string) ([]byte, error) {
	secret, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(secret) != 32 {
		return nil, fault.NotFound
	}
	if base64.RawURLEncoding.EncodeToString(secret) != token {
		return nil, fault.NotFound
	}

	hash := sha256.Sum256([]byte(token))
	return hash[:], nil
}
