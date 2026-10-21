package pow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

func solve(challenge string, bits int) string {
	for i := 0; ; i++ {
		nonce := hex.EncodeToString([]byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)})
		sum := sha256.Sum256([]byte(challenge + nonce))
		if leadingZeroBits(sum[:]) >= bits {
			return nonce
		}
	}
}

func TestProofVerification(t *testing.T) {
	challenge := Challenge{Nonce: "challenge", Purpose: PurposeRegistration, Difficulty: 8, ExpiresAt: time.Now().Add(time.Minute)}
	proof := Proof{Nonce: challenge.Nonce, Solution: solve(challenge.Nonce, challenge.Difficulty)}
	if err := Verify(challenge, proof, PurposeRegistration, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name      string
		challenge Challenge
		proof     Proof
		purpose   Purpose
		user      string
		now       time.Time
		want      error
	}{
		{"wrong purpose", challenge, proof, PurposeAIDiscussion, "", time.Now(), fault.Invalid},
		{"wrong user", challenge, proof, PurposeRegistration, "user", time.Now(), fault.Invalid},
		{"expired", challenge, proof, PurposeRegistration, "", challenge.ExpiresAt, fault.Invalid},
		{"wrong nonce", challenge, Proof{Nonce: "other", Solution: proof.Solution}, PurposeRegistration, "", time.Now(), fault.Invalid},
	} {
		if err := Verify(test.challenge, test.proof, test.purpose, test.user, test.now); !errors.Is(err, test.want) {
			t.Fatalf("%s: %v", test.name, err)
		}
	}
	bound := challenge
	bound.UserID = "user"
	if err := Verify(bound, proof, PurposeRegistration, "", time.Now()); !errors.Is(err, fault.Invalid) {
		t.Fatal("missing user binding")
	}
}

func TestChallengeServicePolicy(t *testing.T) {
	repo := &memoryRepo{}
	s, err := New(repo)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, test := range []struct {
		policy string
		user   string
		want   error
	}{
		{"off", "", fault.Disabled},
		{"registration_only", "", nil},
		{"registration_only", "user", nil},
		{"all_ai", "", fault.Unauthenticated},
		{"all_ai", "user", nil},
	} {
		repo.cfg = usage.Config{PoWMode: test.policy, PoWDifficultyBits: 18}
		_, err := s.Challenge(context.Background(), PurposeRegistration, test.user, now)
		if test.policy == "all_ai" && test.user == "" {
			_, err = s.Required(context.Background(), PurposeAIDiscussion, "")
		}
		if test.want != nil && !errors.Is(err, test.want) {
			t.Fatalf("%+v: %v", test, err)
		}
	}
}

type memoryRepo struct{ cfg usage.Config }

func (r *memoryRepo) Config(context.Context) (usage.Config, error)              { return r.cfg, nil }
func (*memoryRepo) CreateChallenge(context.Context, Challenge, time.Time) error { return nil }
func (*memoryRepo) ConsumeChallenge(context.Context, Challenge, Proof, Purpose, string, time.Time) error {
	return nil
}
