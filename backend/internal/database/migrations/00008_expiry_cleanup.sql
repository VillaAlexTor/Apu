-- +goose Up
CREATE INDEX sessions_expiry_idx ON sessions (expires_at);
CREATE INDEX auth_challenges_expiry_idx ON auth_challenges (expires_at);
CREATE INDEX password_reset_tokens_expiry_idx ON password_reset_tokens (expires_at);

-- +goose Down
DROP INDEX password_reset_tokens_expiry_idx;
DROP INDEX auth_challenges_expiry_idx;
DROP INDEX sessions_expiry_idx;
