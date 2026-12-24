-- +goose Up
-- Keys are opaque, scoped digests. An expired row can be reused immediately.
CREATE TABLE attempt_windows (
    bucket bytea PRIMARY KEY CHECK (octet_length(bucket) = 32),
    attempts integer NOT NULL CHECK (attempts > 0),
    expires_at timestamptz NOT NULL
);
CREATE INDEX attempt_windows_expiry ON attempt_windows (expires_at);

-- +goose Down
DROP TABLE attempt_windows;
