package collaboration

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func TestTokenRoundTrip(t *testing.T) {
	token, hash, err := newToken()
	if err != nil {
		t.Fatal(err)
	}

	secret, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(secret) != 32 {
		t.Fatalf("expected a token encoding 32 bytes: %v", err)
	}

	expected := sha256.Sum256([]byte(token))
	if !bytes.Equal(hash, expected[:]) {
		t.Fatal("stored hash does not match token")
	}

	got, err := tokenHash(token)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, hash) {
		t.Fatal("lookup hash does not match stored hash")
	}
}

func TestTokenHashRejectsInvalidTokens(t *testing.T) {
	tests := []struct {
		name  string
		token string
	}{
		{name: "empty", token: ""},
		{name: "invalid alphabet", token: "***"},
		{
			name:  "too short",
			token: base64.RawURLEncoding.EncodeToString(make([]byte, 31)),
		},
		{
			name:  "too long",
			token: base64.RawURLEncoding.EncodeToString(make([]byte, 33)),
		},
		{
			name:  "padded encoding",
			token: base64.URLEncoding.EncodeToString(make([]byte, 32)),
		},
		{
			name: "embedded newline",
			token: base64.RawURLEncoding.EncodeToString(make([]byte, 32)) +
				"\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hash, err := tokenHash(tt.token)
			if !errors.Is(err, fault.NotFound) {
				t.Fatalf("expected not found, got %v", err)
			}
			if hash != nil {
				t.Fatal("invalid token returned a hash")
			}
		})
	}
}
