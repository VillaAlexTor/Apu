-- +goose Up
CREATE TABLE families (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 160 AND btrim(name) <> ''),
    created_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    create_key_hash BYTEA,
    create_name_hash BYTEA,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, created_by, create_key_hash),
    CHECK ((create_key_hash IS NULL) = (create_name_hash IS NULL)),
    CHECK (octet_length(create_key_hash) = 32 AND octet_length(create_name_hash) = 32)
);

CREATE TABLE family_guardians (
    tenant_id UUID NOT NULL,
    family_id UUID NOT NULL,
    user_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, family_id, user_id),
    FOREIGN KEY (tenant_id, family_id) REFERENCES families(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, user_id) REFERENCES tenant_users(tenant_id, user_id) ON DELETE RESTRICT
);

CREATE INDEX family_guardians_user_idx ON family_guardians (tenant_id, user_id, family_id);

-- +goose Down
DROP TABLE family_guardians;
DROP TABLE families;
