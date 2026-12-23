-- +goose Up
-- Invalidate in-flight authentication as well as sessions already issued.
ALTER TABLE users ADD COLUMN auth_version BIGINT NOT NULL DEFAULT 0 CHECK (auth_version >= 0);

-- +goose Down
ALTER TABLE users DROP COLUMN auth_version;
