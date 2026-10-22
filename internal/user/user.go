// Package user owns accounts and opaque, revocable sessions.
package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"golang.org/x/crypto/bcrypt"
)

type Role string

const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
)

type User struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

type Account struct {
	User         User
	PasswordHash []byte
}

type Session struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      User      `json:"user"`
}

type Repository interface {
	CreateUser(context.Context, string, string, []byte) (User, error)
	CreateUserWithCode(context.Context, string, string, []byte, string, time.Time) (User, error)
	FindAccount(context.Context, string) (Account, error)
	CreateSession(context.Context, []byte, string, time.Time) error
	SessionUser(context.Context, []byte, time.Time) (User, error)
	DeleteSession(context.Context, []byte) error
}

type Service struct {
	repo      Repository
	dummyHash []byte
}

func New(repo Repository) (*Service, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("initialize password comparison: %w", err)
	}
	return &Service{repo: repo, dummyHash: hash}, nil
}

func normalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	a, err := mail.ParseAddress(value)
	if err != nil || a.Address != value || len(value) > 254 || !strings.Contains(value, ".") {
		return "", fault.Invalid
	}
	return value, nil
}

// PrepareCredentials applies the account email and password policy and returns a bcrypt hash.
func PrepareCredentials(email, password string) (string, []byte, error) {
	email, err := normalizeEmail(email)
	if err != nil || len(password) < 12 || len(password) > 72 {
		return "", nil, fault.Invalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", nil, fmt.Errorf("hash password: %w", err)
	}
	return email, hash, nil
}

func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email, hash, err := PrepareCredentials(email, password)
	if err != nil {
		return User{}, err
	}
	return s.repo.CreateUser(ctx, rand.Text(), email, hash)
}

func (s *Service) RegisterWithCode(ctx context.Context, email, password, code string) (User, error) {
	if strings.TrimSpace(code) == "" {
		return User{}, fault.Invalid
	}
	email, hash, err := PrepareCredentials(email, password)
	if err != nil {
		return User{}, err
	}
	return s.repo.CreateUserWithCode(ctx, rand.Text(), email, hash, code, time.Now().UTC())
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email, err := normalizeEmail(email)
	if err != nil || len(password) > 72 || len(password) < 1 {
		return Session{}, fault.Unauthenticated
	}
	account, err := s.repo.FindAccount(ctx, email)
	if err != nil {
		if !errors.Is(err, fault.NotFound) {
			return Session{}, err
		}
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return Session{}, fault.Unauthenticated
	}
	if bcrypt.CompareHashAndPassword(account.PasswordHash, []byte(password)) != nil {
		return Session{}, fault.Unauthenticated
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Session{}, fmt.Errorf("generate session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	expires := time.Now().UTC().Add(7 * 24 * time.Hour)
	hash := sha256.Sum256([]byte(token))
	if err := s.repo.CreateSession(ctx, hash[:], account.User.ID, expires); err != nil {
		return Session{}, err
	}
	return Session{Token: token, ExpiresAt: expires, User: account.User}, nil
}

func tokenHash(token string) ([]byte, error) {
	secret, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(secret) != 32 {
		return nil, fault.Unauthenticated
	}
	hash := sha256.Sum256([]byte(token))
	return hash[:], nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	hash, err := tokenHash(token)
	if err != nil {
		return User{}, err
	}
	return s.repo.SessionUser(ctx, hash, time.Now().UTC())
}

func (s *Service) Logout(ctx context.Context, token string) error {
	hash, err := tokenHash(token)
	if err != nil {
		return err
	}
	return s.repo.DeleteSession(ctx, hash)
}
