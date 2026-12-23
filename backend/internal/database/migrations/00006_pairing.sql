-- +goose Up
CREATE TABLE pairing_codes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    family_id UUID NOT NULL,
    issuer_id UUID NOT NULL,
    issuer_role TEXT NOT NULL CHECK (issuer_role IN ('tenant_owner','tenant_admin','guardian')),
    selector_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(selector_hash) = 32),
    code_hash BYTEA NOT NULL CHECK (octet_length(code_hash) = 32),
    preview_hash BYTEA CHECK (octet_length(preview_hash) = 32),
    attempts SMALLINT NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() + interval '5 minutes',
    FOREIGN KEY (tenant_id, family_id) REFERENCES families(tenant_id, id),
    FOREIGN KEY (tenant_id, issuer_id) REFERENCES tenant_users(tenant_id, user_id),
    UNIQUE (tenant_id, family_id, issuer_id)
);
CREATE INDEX pairing_expiry_idx ON pairing_codes (expires_at);

CREATE TABLE devices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    family_id UUID NOT NULL,
    paired_by UUID NOT NULL,
    alias TEXT NOT NULL CHECK (char_length(alias) BETWEEN 1 AND 80),
    app_version TEXT NOT NULL CHECK (char_length(app_version) BETWEEN 1 AND 40),
    public_key BYTEA UNIQUE,
    consent_version TEXT NOT NULL CHECK (consent_version = 'pairing-v1'),
    paired_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    revoked_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id, family_id) REFERENCES families(tenant_id, id),
    FOREIGN KEY (tenant_id, paired_by) REFERENCES tenant_users(tenant_id, user_id),
    CHECK ((revoked_at IS NULL) = (public_key IS NOT NULL))
);
CREATE INDEX devices_active_idx ON devices (tenant_id, family_id) WHERE revoked_at IS NULL;

CREATE TABLE device_nonces (
    device_id UUID NOT NULL REFERENCES devices(id),
    nonce UUID NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY(device_id,nonce)
);
CREATE INDEX device_nonces_expiry_idx ON device_nonces (expires_at);

-- +goose Down
DROP TABLE device_nonces;
DROP TABLE devices;
DROP TABLE pairing_codes;
