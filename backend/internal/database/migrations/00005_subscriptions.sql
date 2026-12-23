-- +goose Up
CREATE TABLE subscriptions (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
    plan_code TEXT NOT NULL DEFAULT 'family' CHECK (plan_code IN ('basic', 'family', 'professional')),
    status TEXT NOT NULL DEFAULT 'trial' CHECK (status IN ('trial', 'active', 'past_due', 'cancelled', 'terminated')),
    paused BOOLEAN NOT NULL DEFAULT false,
    period_start TIMESTAMPTZ NOT NULL DEFAULT now(),
    period_end TIMESTAMPTZ NOT NULL DEFAULT now() + interval '336 hours',
    grace_until TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (period_end > period_start),
    CHECK ((status = 'past_due') = (grace_until IS NOT NULL)),
    CHECK (grace_until IS NULL OR grace_until >= period_end)
);

-- Preserve all memberships and families, even above the largest plan.
INSERT INTO subscriptions (tenant_id, plan_code)
SELECT t.id, CASE WHEN
    (SELECT count(*) FROM tenant_users m WHERE m.tenant_id = t.id AND m.status <> 'deactivated') > 5
    OR (SELECT count(*) FROM families f WHERE f.tenant_id = t.id) > 5
    THEN 'professional' ELSE 'family' END
FROM tenants t;

-- The event and its audit entry commit with the new version. No payment credentials.
CREATE TABLE simulated_payments (
    event_id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES subscriptions(tenant_id) ON DELETE RESTRICT,
    actor_user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    expected_version BIGINT NOT NULL CHECK (expected_version > 0),
    outcome TEXT NOT NULL CHECK (outcome IN ('approved', 'failed')),
    amount_minor BIGINT NOT NULL CHECK (amount_minor BETWEEN 1 AND 999999999),
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, expected_version)
);

-- +goose Down
DROP TABLE simulated_payments;
DROP TABLE subscriptions;
