package user

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type memoryUsers struct {
	account Account
	hash    []byte
	expires time.Time
}

func (r *memoryUsers) CreateUser(_ context.Context, id, email string, hash []byte) (User, error) {
	if r.account.User.ID != "" {
		return User{}, fault.Conflict
	}
	u := User{ID: id, Email: email}
	r.account = Account{User: u, PasswordHash: hash}
	return u, nil
}
func (r *memoryUsers) CreateUserWithCode(_ context.Context, id, email string, hash []byte, code string, _ time.Time) (User, error) {
	if code != "valid-code" {
		return User{}, fault.Invalid
	}
	return r.CreateUser(context.Background(), id, email, hash)
}
func (r *memoryUsers) FindAccount(_ context.Context, email string) (Account, error) {
	if email != r.account.User.Email {
		return Account{}, fault.NotFound
	}
	return r.account, nil
}
func (r *memoryUsers) CreateSession(_ context.Context, hash []byte, _ string, expires time.Time) error {
	r.hash = hash
	r.expires = expires
	return nil
}
func (r *memoryUsers) SessionUser(_ context.Context, hash []byte, now time.Time) (User, error) {
	if string(hash) != string(r.hash) || !now.Before(r.expires) {
		return User{}, fault.Unauthenticated
	}
	return r.account.User, nil
}
func (r *memoryUsers) DeleteSession(_ context.Context, _ []byte) error { r.hash = nil; return nil }

func TestAccountSessionLifecycle(t *testing.T) {
	r := &memoryUsers{}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, err := s.Register(ctx, " Person@Example.com ", "long-secret-password")
	if err != nil || u.Email != "person@example.com" {
		t.Fatalf("register %v %v", u, err)
	}
	if string(r.account.PasswordHash) == "long-secret-password" {
		t.Fatal("password stored in plaintext")
	}
	for _, email := range []string{"person@example.com", "missing@example.com"} {
		if _, err := s.Login(ctx, email, "wrong-password"); !errors.Is(err, fault.Unauthenticated) {
			t.Fatal(err)
		}
	}
	session, err := s.Login(ctx, u.Email, "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(session.Token))
	if string(r.hash) != string(hash[:]) {
		t.Fatal("session token not hashed")
	}
	if got, err := s.Authenticate(ctx, session.Token); err != nil || got.ID != u.ID {
		t.Fatalf("authenticate %v %v", got, err)
	}
	r.expires = time.Now().Add(-time.Second)
	if _, err := s.Authenticate(ctx, session.Token); !errors.Is(err, fault.Unauthenticated) {
		t.Fatal(err)
	}
	r.expires = session.ExpiresAt
	if err := s.Logout(ctx, session.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, session.Token); !errors.Is(err, fault.Unauthenticated) {
		t.Fatal(err)
	}
}

func TestInvalidRegistration(t *testing.T) {
	s, err := New(&memoryUsers{})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct{ email, password string }{{"not-email", "long-secret-password"}, {"Name <person@example.com>", "long-secret-password"}, {"person@example.com", "short"}} {
		if _, err := s.Register(context.Background(), input.email, input.password); !errors.Is(err, fault.Invalid) {
			t.Fatal(err)
		}
	}
}

func TestRegisterWithCodePassesAdmissionCode(t *testing.T) {
	s, err := New(&memoryUsers{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterWithCode(context.Background(), "code@example.com", "long-secret-password", "invalid"); !errors.Is(err, fault.Invalid) {
		t.Fatalf("invalid code: %v", err)
	}
	if _, err := s.RegisterWithCode(context.Background(), "code@example.com", "long-secret-password", "valid-code"); err != nil {
		t.Fatal(err)
	}
}
