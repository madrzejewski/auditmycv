-- +goose Up
-- Legacy sessions and login links do not record the identity proven at issue.
ALTER TABLE users ADD COLUMN session_version bigint NOT NULL DEFAULT 1;
DELETE FROM sessions;
DELETE FROM login_tokens;
ALTER TABLE login_tokens ADD COLUMN recipient citext NOT NULL;

-- Legacy signup could set a password before verification, and a session
-- opened before promotion could replace an administrator’s password.
UPDATE users SET password_hash = NULL WHERE password_hash IS NOT NULL;

ALTER TABLE users ADD CONSTRAINT users_password_after_verification
    CHECK (password_hash IS NULL OR email_verified_at IS NOT NULL);

CREATE INDEX scans_anonymous_claim_idx ON scans (claim_hash) WHERE user_id IS NULL AND claim_hash IS NOT NULL;

-- +goose Down
DROP INDEX scans_anonymous_claim_idx;
ALTER TABLE users DROP CONSTRAINT users_password_after_verification;
ALTER TABLE login_tokens DROP COLUMN recipient;
ALTER TABLE users DROP COLUMN session_version;
