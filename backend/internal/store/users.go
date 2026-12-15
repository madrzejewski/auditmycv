package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrEmailTaken = errors.New("email already registered")

type User struct {
	ID                string
	Email             string
	PasswordHash      *string
	EmailVerifiedAt   *time.Time
	IsAdmin           bool
	CreatedAt         time.Time
	SessionsRevokedAt *time.Time // sessions opened before are refused
}

func (u *User) Verified() bool { return u.EmailVerifiedAt != nil }

const userCols = `id, email, password_hash, email_verified_at, is_admin, created_at, sessions_revoked_at`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailVerifiedAt, &u.IsAdmin, &u.CreatedAt, &u.SessionsRevokedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) CreateUser(ctx context.Context, email string, passwordHash *string) (*User, error) {
	u, err := scanUser(s.Pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING `+userCols, email, passwordHash))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrEmailTaken
	}
	return u, err
}

func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email = $1`, email))
}

func (s *Store) SetPassword(ctx context.Context, userID, hash string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, hash)
	return err
}

func (s *Store) MarkVerified(ctx context.Context, userID string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE users SET email_verified_at = coalesce(email_verified_at, now()) WHERE id = $1`, userID)
	return err
}

// UpsertAdmin creates or updates an admin account: verified email, admin
// flag, and the given password hash.
func (s *Store) UpsertAdmin(ctx context.Context, email, passwordHash string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `INSERT INTO users (email, password_hash, email_verified_at, is_admin)
		VALUES ($1, $2, now(), true)
		ON CONFLICT (email) DO UPDATE SET password_hash = excluded.password_hash, is_admin = true,
		email_verified_at = coalesce(users.email_verified_at, now())
		RETURNING `+userCols, email, passwordHash))
}

// DeleteUser removes the account; scans, sessions and tokens go with it
// (ON DELETE CASCADE).
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	return err
}

// --- one-time tokens ------------------------------------------------------

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) CreateLoginToken(ctx context.Context, userID, purpose, token string, ttl time.Duration) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO login_tokens (token_hash, user_id, purpose, expires_at)
		VALUES ($1, $2, $3, now() + $4::interval)`, hashToken(token), userID, purpose, ttl.String())
	return err
}

// ConsumeLoginToken marks a valid token used and returns its user, once.
func (s *Store) ConsumeLoginToken(ctx context.Context, purpose, token string) (string, error) {
	var userID string
	err := s.Pool.QueryRow(ctx, `UPDATE login_tokens SET used_at = now()
		WHERE token_hash = $1 AND purpose = $2 AND used_at IS NULL AND expires_at > now()
		RETURNING user_id`, hashToken(token), purpose).Scan(&userID)
	return userID, notFound(err)
}
