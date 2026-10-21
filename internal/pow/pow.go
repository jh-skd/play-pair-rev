// Package pow owns proof-of-work challenge policy and verification.
package pow

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

type Purpose string

const (
	PurposeRegistration Purpose = "registration"
	PurposeAIDiscussion Purpose = "ai_discussion"
)

type Config struct {
	Mode       string
	Difficulty int
}

func configFromUsage(value usage.Config) Config {
	return Config{Mode: value.PoWMode, Difficulty: value.PoWDifficultyBits}
}

type Challenge struct {
	Nonce      string
	Purpose    Purpose
	UserID     string
	Difficulty int
	ExpiresAt  time.Time
}

type Proof struct {
	Nonce    string
	Solution string
}

type Repository interface {
	Config(context.Context) (usage.Config, error)
	CreateChallenge(context.Context, Challenge, time.Time) error
	ConsumeChallenge(context.Context, Challenge, Proof, Purpose, string, time.Time) error
}

var errNotRequired = errors.New("proof not required")

type Service struct{ repo Repository }

func New(repo Repository) (*Service, error) {
	if repo == nil {
		return nil, fault.Invalid
	}
	return &Service{repo: repo}, nil
}

func (s *Service) Challenge(ctx context.Context, purpose Purpose, userID string, now time.Time) (Challenge, error) {
	stored, err := s.repo.Config(ctx)
	if err != nil {
		return Challenge{}, err
	}
	cfg := configFromUsage(stored)
	if err := policy(cfg.Mode, purpose, userID); err != nil {
		if errors.Is(err, errNotRequired) {
			return Challenge{}, fault.Disabled
		}
		return Challenge{}, err
	}
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Challenge{}, err
	}
	challenge := Challenge{Nonce: base64.RawURLEncoding.EncodeToString(random[:]), Purpose: purpose, UserID: userID, Difficulty: cfg.Difficulty, ExpiresAt: now.UTC().Add(5 * time.Minute)}
	if err := s.repo.CreateChallenge(ctx, challenge, now.UTC()); err != nil {
		return Challenge{}, err
	}
	return challenge, nil
}

func (s *Service) Verify(ctx context.Context, proof Proof, purpose Purpose, userID string, now time.Time) error {
	if strings.TrimSpace(proof.Nonce) == "" || strings.TrimSpace(proof.Solution) == "" {
		return fault.PoWInvalid
	}
	err := s.repo.ConsumeChallenge(ctx, Challenge{Nonce: proof.Nonce}, proof, purpose, userID, now.UTC())
	if err != nil && (errors.Is(err, fault.Invalid) || errors.Is(err, fault.NotFound)) {
		return fault.PoWInvalid
	}
	return err
}

func (s *Service) Required(ctx context.Context, purpose Purpose, userID string) (bool, error) {
	stored, err := s.repo.Config(ctx)
	if err != nil {
		return false, err
	}
	err = policy(configFromUsage(stored).Mode, purpose, userID)
	if errors.Is(err, errNotRequired) {
		return false, nil
	}
	return err == nil, err
}

func policy(mode string, purpose Purpose, userID string) error {
	switch mode {
	case "off":
		return errNotRequired
	case "registration_only":
		if purpose != PurposeRegistration {
			return errNotRequired
		}
		return nil
	case "all_ai":
		if purpose == PurposeAIDiscussion && userID == "" {
			return fault.Unauthenticated
		}
		return nil
	default:
		return fault.Invalid
	}
}

func VerifyChallenge(challenge Challenge, proof Proof, purpose Purpose, userID string, now time.Time) error {
	if challenge.Purpose != purpose || challenge.UserID != userID || !now.Before(challenge.ExpiresAt) || challenge.Difficulty < 0 || challenge.Difficulty > 64 || proof.Nonce != challenge.Nonce {
		return fault.Invalid
	}
	sum := sha256.Sum256([]byte(challenge.Nonce + proof.Solution))
	if leadingZeroBits(sum[:]) < challenge.Difficulty {
		return fault.Invalid
	}
	return nil
}

func Verify(challenge Challenge, proof Proof, purpose Purpose, userID string, now time.Time) error {
	return VerifyChallenge(challenge, proof, purpose, userID, now)
}

func leadingZeroBits(value []byte) int {
	count := 0
	for _, b := range value {
		for bit := 7; bit >= 0; bit-- {
			if b&(1<<bit) == 0 {
				count++
			} else {
				return count
			}
		}
	}
	return count
}
