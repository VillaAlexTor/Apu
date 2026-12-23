-- +goose Up
-- A short-lived, keyed receipt lets a phone retry after a lost response.
CREATE TABLE location_batches (
    device_id UUID NOT NULL,
    consent_id UUID NOT NULL,
    batch_id UUID NOT NULL,
    receipt BYTEA NOT NULL CHECK (octet_length(receipt)=32),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()+interval '24 hours',
    PRIMARY KEY(device_id,consent_id,batch_id),
    FOREIGN KEY(device_id,consent_id) REFERENCES location_consents(device_id,id)
);
CREATE INDEX location_batches_expiry_idx ON location_batches(expires_at);

-- +goose Down
DROP TABLE location_batches;
