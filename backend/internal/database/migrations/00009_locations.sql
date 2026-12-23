-- +goose Up
-- Pairing never creates a location consent. Each new request has its own ID.
CREATE TABLE location_consents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL REFERENCES devices(id),
    requested_by UUID NOT NULL REFERENCES users(id),
    requested_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    version TEXT NOT NULL CHECK (version = 'location-v1'),
    granted_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    CHECK (granted_at IS NULL OR granted_at >= requested_at),
    CHECK (revoked_at IS NULL OR revoked_at >= coalesce(granted_at,requested_at)),
    UNIQUE(device_id,id)
);
CREATE UNIQUE INDEX location_open_consent_idx ON location_consents(device_id)
    WHERE revoked_at IS NULL;

CREATE TABLE location_samples (
    device_id UUID NOT NULL,
    consent_id UUID NOT NULL,
    event_id UUID NOT NULL,
    captured_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    ciphertext BYTEA NOT NULL CHECK (octet_length(ciphertext) BETWEEN 29 AND 1024),
    PRIMARY KEY(device_id,event_id),
    FOREIGN KEY(device_id,consent_id) REFERENCES location_consents(device_id,id)
);
CREATE INDEX location_history_idx ON location_samples(device_id,consent_id,captured_at DESC,event_id DESC);
CREATE INDEX location_expiry_idx ON location_samples(captured_at);

-- +goose Down
DROP TABLE location_samples;
DROP TABLE location_consents;
