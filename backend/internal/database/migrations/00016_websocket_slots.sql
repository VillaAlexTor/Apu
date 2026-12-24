-- +goose Up
-- Leases are disposable. No session identifiers, tokens or device data.
CREATE UNLOGGED TABLE websocket_slots (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    slot smallint NOT NULL CHECK (slot BETWEEN 1 AND 6),
    lease_id uuid NOT NULL DEFAULT gen_random_uuid(),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, slot)
);
CREATE INDEX websocket_slots_expiry ON websocket_slots (expires_at);

-- +goose Down
DROP TABLE websocket_slots;
