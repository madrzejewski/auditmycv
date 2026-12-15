package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrEmailTaken = errors.New("email already registered")

type User struct {
	ID                string
	Email             string
	PasswordHash      *string
	EmailVerifiedAt   *time.Time
	IsAdmin           bool
	CreatedAt         time.Time
	SessionsRevokedAt *time.Time
	SessionVersion    int64 // captured when credentials are proved
}

func (u *User) Verified() bool { return u.EmailVerifiedAt != nil }

const userCols = `id, email, password_hash, email_verified_at, is_admin, created_at, sessions_revoked_at, session_version`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailVerifiedAt, &u.IsAdmin, &u.CreatedAt, &u.SessionsRevokedAt, &u.SessionVersion)
	if err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) FindOrCreateUser(ctx context.Context, email string) (*User, bool, error) {
	u, err := scanUser(s.Pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ($1)
		ON CONFLICT (email) DO NOTHING RETURNING `+userCols, email))
	if errors.Is(err, ErrNotFound) {
		u, err = s.UserByEmail(ctx, email)
		return u, false, err
	}
	return u, err == nil, err
}

func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email = $1`, email))
}

// SetPassword replaces a verified account's password and revokes older sessions atomically.
func (s *Store) SetPassword(ctx context.Context, u *User, hash string) (*User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `UPDATE users SET password_hash = $3,
		session_version = session_version + 1, sessions_revoked_at = clock_timestamp()
		WHERE id = $1 AND session_version = $2 AND email_verified_at IS NOT NULL RETURNING `+userCols,
		u.ID, u.SessionVersion, hash))
}

// UpsertAdmin serializes provisioning of this address. An existing verified
// admin with the desired password keeps their current sessions and links.
func (s *Store) UpsertAdmin(ctx context.Context, email, hash string, matches func(string) bool) (bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash, email_verified_at, is_admin)
		VALUES ($1, $2, now(), true) ON CONFLICT (email) DO NOTHING`, email, hash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, tx.Commit(ctx)
	}
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email = $1 FOR UPDATE`, email))
	if err != nil {
		return false, err
	}
	if u.IsAdmin && u.Verified() && u.PasswordHash != nil && matches(*u.PasswordHash) {
		return false, tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, `UPDATE users SET password_hash = $2, is_admin = true,
		email_verified_at = coalesce(email_verified_at, now()),
		sessions_revoked_at = clock_timestamp(), session_version = session_version + 1 WHERE id = $1`, u.ID, hash); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM login_tokens WHERE user_id = $1`, u.ID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// DeleteUser removes the account and cascades to its reports and tokens.
// Session validation rejects a missing account.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	return err
}

// --- one-time tokens ------------------------------------------------------

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) CreateLoginToken(ctx context.Context, u *User, purpose, token string, ttl time.Duration) error {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO login_tokens (token_hash, user_id, recipient, purpose, expires_at)
		SELECT $1, id, email, $2, now() + $3::interval FROM users
		WHERE id = $4 AND email = $5 AND session_version = $6 FOR SHARE`,
		hashToken(token), purpose, ttl.String(), u.ID, u.Email, u.SessionVersion)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) LoginTokenRecipient(ctx context.Context, purpose, token string) (string, error) {
	var email string
	err := s.Pool.QueryRow(ctx, `SELECT u.email FROM login_tokens t JOIN users u ON u.id = t.user_id AND u.email = t.recipient
		WHERE t.token_hash = $1 AND t.purpose = $2 AND t.used_at IS NULL AND t.expires_at > now()`,
		hashToken(token), purpose).Scan(&email)
	return email, notFound(err)
}

// ConsumeLoginToken serializes with identity changes, consumes the link once,
// and returns the account version actually authenticated by that proof.
func (s *Store) ConsumeLoginToken(ctx context.Context, purpose, token, recipient string) (*User, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	hash := hashToken(token)
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM users
		WHERE id = (SELECT user_id FROM login_tokens WHERE token_hash = $1) AND email = $2 FOR UPDATE`, hash, recipient))
	if err != nil {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `UPDATE login_tokens SET used_at = clock_timestamp()
		WHERE token_hash = $1 AND user_id = $2 AND recipient = $3 AND purpose = $4
		AND used_at IS NULL AND expires_at > clock_timestamp()`, hash, u.ID, u.Email, purpose)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	if !u.Verified() {
		u, err = scanUser(tx.QueryRow(ctx, `UPDATE users SET email_verified_at = now(), password_hash = NULL,
			session_version = session_version + 1, sessions_revoked_at = clock_timestamp() WHERE id = $1 RETURNING `+userCols, u.ID))
		if err != nil {
			return nil, err
		}
	}
	return u, tx.Commit(ctx)
}
