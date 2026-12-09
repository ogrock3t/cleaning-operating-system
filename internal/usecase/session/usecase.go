package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

var (
	ErrCredentials = errors.New("invalid credentials")
	ErrSession     = errors.New("session required")
)

type Repository interface {
	Account(context.Context, string) (model.StaffUser, string, error)
	Create(context.Context, uuid.UUID, string, [32]byte, string, time.Time, time.Time, []byte) (bool, error)
	Find(context.Context, [32]byte, time.Time) (model.Session, bool, error)
	Revoke(context.Context, [32]byte, time.Time) error
}

type Service struct {
	repo        Repository
	verify      func(string, string) bool
	verifySlots chan struct{}
	now         func() time.Time
}

func New(repo Repository, verify func(string, string) bool, now func() time.Time) *Service {
	return &Service{repo: repo, verify: verify, verifySlots: make(chan struct{}, 4), now: now}
}

func (s *Service) SignIn(ctx context.Context, login, password, previousToken string) (model.Session, string, error) {
	user, hash, err := s.repo.Account(ctx, login)
	if err != nil {
		return model.Session{}, "", err
	}
	select {
	case s.verifySlots <- struct{}{}:
	case <-ctx.Done():
		return model.Session{}, "", ctx.Err()
	}
	valid := s.verify(password, hash)
	<-s.verifySlots
	if !valid || user.ID == uuid.Nil {
		return model.Session{}, "", ErrCredentials
	}

	token, err := randomToken()
	if err != nil {
		return model.Session{}, "", err
	}
	csrf, err := randomToken()
	if err != nil {
		return model.Session{}, "", err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	expires := now.Add(12 * time.Hour)
	var previousHash []byte
	if len(previousToken) == 43 {
		digest := sha256.Sum256([]byte(previousToken))
		previousHash = digest[:]
	}
	created, err := s.repo.Create(ctx, user.ID, hash, sha256.Sum256([]byte(token)), csrf, now, expires, previousHash)
	if err != nil {
		return model.Session{}, "", err
	}
	if !created {
		return model.Session{}, "", ErrCredentials
	}
	return model.Session{User: user, CSRFToken: csrf, ExpiresAt: expires}, token, nil
}

func (s *Service) Find(ctx context.Context, token string) (model.Session, error) {
	if len(token) != 43 {
		return model.Session{}, ErrSession
	}
	session, found, err := s.repo.Find(ctx, sha256.Sum256([]byte(token)), s.now().UTC())
	if err != nil {
		return model.Session{}, err
	}
	if !found {
		return model.Session{}, ErrSession
	}
	return session, nil
}

func (s *Service) SignOut(ctx context.Context, token string) error {
	return s.repo.Revoke(ctx, sha256.Sum256([]byte(token)), s.now().UTC())
}

func randomToken() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}
