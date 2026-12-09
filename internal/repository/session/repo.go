package session

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Repository struct{ tx *transaction.Manager }

func New(tx *transaction.Manager) *Repository { return &Repository{tx: tx} }

func (r *Repository) Account(ctx context.Context, login string) (model.StaffUser, string, error) {
	var user model.StaffUser
	var hash string
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		SELECT id, login, name, role, building_id, active, password_hash
		FROM users WHERE login = $1 AND active`, login).
		Scan(&user.ID, &user.Login, &user.Name, &user.Role, &user.BuildingID, &user.Active, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.StaffUser{}, "", nil
	}
	return user, hash, err
}

func (r *Repository) Create(ctx context.Context, userID uuid.UUID, passwordHash string, hash [32]byte, csrf string, at, expires time.Time, previousHash []byte) (bool, error) {
	var created bool
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		WITH created AS (
			INSERT INTO sessions(user_id, token_hash, csrf_token, created_at, expires_at)
			SELECT id, $2, $3, $4, $5 FROM users WHERE id = $1 AND active AND password_hash = $6
			RETURNING id
		), revoked AS (
			UPDATE sessions SET revoked_at = $4
			WHERE token_hash = $7 AND revoked_at IS NULL AND EXISTS (SELECT 1 FROM created)
		)
		SELECT EXISTS (SELECT 1 FROM created)`, userID, hash[:], csrf, at, expires, passwordHash, previousHash).Scan(&created)
	return created, err
}

func (r *Repository) Find(ctx context.Context, hash [32]byte, at time.Time) (model.Session, bool, error) {
	var session model.Session
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		SELECT s.id, u.id, u.login, u.name, u.role, u.building_id, u.active, s.csrf_token, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > $2 AND u.active`, hash[:], at).
		Scan(&session.ID, &session.User.ID, &session.User.Login, &session.User.Name, &session.User.Role,
			&session.User.BuildingID, &session.User.Active, &session.CSRFToken, &session.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Session{}, false, nil
	}
	session.ExpiresAt = session.ExpiresAt.UTC()
	return session, err == nil, err
}

func (r *Repository) Revoke(ctx context.Context, hash [32]byte, at time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, `
		UPDATE sessions SET revoked_at = $2 WHERE token_hash = $1 AND revoked_at IS NULL`, hash[:], at)
	return err
}
