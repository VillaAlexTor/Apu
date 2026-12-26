#!/bin/sh
# Only for the synthetic PostgreSQL 18 service created by the browser tests.
set -eu
set -o pipefail
[ "${POSTGRES_DB:-}" = "apu_e2e" ] || { echo "Expected the disposable apu_e2e database" >&2; exit 1; }
export PGUSER="${POSTGRES_USER:?}" PGHOST=/var/run/postgresql
target="apu_restore_$(tr -d '-' < /proc/sys/kernel/random/uuid)"
createdb --template=template0 "$target"
trap 'dropdb "$target"' EXIT

# Compare the actual journey and schema version across a logical restore. No
# database files, passwords, account data or connection strings go to the host.
snapshot() {
    psql -X -Aqt -v ON_ERROR_STOP=1 -d "$1" <<'SQL'
SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied),
       (SELECT count(*) FROM users), (SELECT count(*) FROM tenant_users),
       (SELECT count(*) FROM user_invitations WHERE revoked_at IS NOT NULL),
       (SELECT count(*) FROM user_invitations WHERE accepted_at IS NOT NULL),
       (SELECT count(*) FROM families), (SELECT count(*) FROM family_guardians),
       (SELECT count(*) FROM devices WHERE revoked_at IS NOT NULL),
       (SELECT count(*) FROM subscriptions WHERE status='cancelled'),
       (SELECT count(*) FROM simulated_payments WHERE outcome='approved'),
       (SELECT count(*) FROM simulated_payments WHERE outcome='failed'),
       (SELECT count(*) FROM location_consents WHERE revoked_at IS NOT NULL),
       (SELECT count(*) FROM location_samples),
       (SELECT count(*) FROM usage_reports),
       (SELECT count(*) FROM limit_proposals),
       (SELECT sha256(string_agg(ciphertext, ''::bytea ORDER BY device_id)) FROM limit_proposals),
       (SELECT sha256(string_agg(ciphertext, ''::bytea ORDER BY device_id,day)) FROM usage_reports),
       (SELECT sha256(string_agg(ciphertext, ''::bytea ORDER BY device_id,event_id)) FROM location_samples),
       (SELECT count(*) FROM location_batches),
       (SELECT sha256(string_agg(receipt, ''::bytea ORDER BY device_id,consent_id,batch_id)) FROM location_batches),
       (SELECT count(*) FROM geofences), (SELECT count(*) FROM geofence_events),
       (SELECT count(*) FROM audit_log);
SQL
}
before=$(snapshot "$POSTGRES_DB")
# Never restore credentials that may have been used or revoked since the
# snapshot. Keep the table definitions and preserve shared attempt limits.
pg_dump --format=custom --no-acl \
    --exclude-table-data=public.sessions \
    --exclude-table-data=public.auth_challenges \
    --exclude-table-data=public.password_reset_tokens \
    --exclude-table-data=public.mfa_recovery_codes \
    --exclude-table-data=public.pairing_codes \
    --exclude-table-data=public.websocket_slots "$POSTGRES_DB" |
    pg_restore --no-owner --no-acl --single-transaction --exit-on-error -d "$target"
[ "$before" = "$(snapshot "$target")" ] || { echo "Restored counts differ" >&2; exit 1; }

psql -X -q -v ON_ERROR_STOP=1 -d "$target" <<'SQL'
DO $$
DECLARE
    second_tenant uuid;
    other_user uuid;
    first_family uuid;
BEGIN
    IF current_database() !~ '^apu_restore_[0-9a-f]{32}$' THEN
        RAISE EXCEPTION 'Unexpected restore target';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM attempt_windows WHERE attempts > 0 AND octet_length(bucket) = 32) THEN
        RAISE EXCEPTION 'Missing shared attempt counters after restore';
    END IF;
    IF EXISTS (SELECT 1 FROM websocket_slots)
        OR EXISTS (SELECT 1 FROM sessions)
        OR EXISTS (SELECT 1 FROM auth_challenges)
        OR EXISTS (SELECT 1 FROM password_reset_tokens)
        OR EXISTS (SELECT 1 FROM mfa_recovery_codes)
        OR EXISTS (SELECT 1 FROM pairing_codes) THEN
        RAISE EXCEPTION 'A temporary credential or lease survived the restore';
    END IF;
    -- Preserve invitation history, but require a newly issued activation link.
    UPDATE user_invitations SET revoked_at=clock_timestamp()
        WHERE accepted_at IS NULL AND revoked_at IS NULL;
    IF EXISTS (SELECT 1 FROM user_invitations WHERE accepted_at IS NULL AND revoked_at IS NULL) THEN
        RAISE EXCEPTION 'A pending invitation survived the restore';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM subscriptions s
        JOIN families f ON f.tenant_id=s.tenant_id
        JOIN simulated_payments p ON p.tenant_id=s.tenant_id AND p.outcome='approved'
        JOIN devices d ON d.tenant_id=f.tenant_id AND d.family_id=f.id
        WHERE s.status='cancelled' AND d.revoked_at IS NOT NULL AND d.public_key IS NULL
    ) OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='subscription.cancel') THEN
        RAISE EXCEPTION 'Missing subscription, audit or revoked device';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM location_consents c
        JOIN devices d ON d.id=c.device_id
        WHERE c.granted_at IS NOT NULL AND c.revoked_at IS NOT NULL AND d.revoked_at IS NULL
          AND d.public_key IS NOT NULL
          AND c.allow_geofences AND c.history_days BETWEEN 1 AND 90
          AND (SELECT count(*) FROM location_samples l WHERE l.consent_id=c.id) = 35
          AND (SELECT count(*) FROM location_batches b WHERE b.consent_id=c.id) = 2
    ) OR EXISTS (SELECT 1 FROM location_consents WHERE revoked_at IS NULL)
      OR EXISTS (SELECT 1 FROM geofences) OR EXISTS (SELECT 1 FROM geofence_events)
      OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='location.read')
      OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='geofence.removed') THEN
        RAISE EXCEPTION 'Missing encrypted history, receipts, consent closure or geofence removal';
    END IF;
    IF (SELECT count(*) FROM limit_proposals) <> 1 OR NOT EXISTS (
        SELECT 1 FROM limit_proposals p JOIN devices d ON p.device_id=d.id
        WHERE d.revoked_at IS NULL AND d.limit_revision=5 AND octet_length(p.ciphertext)=39
    ) OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='usage.proposal_withdrawn') THEN
        RAISE EXCEPTION 'Timing proposal or revision missing';
    END IF;
    IF (SELECT count(*) FROM usage_reports) <> 1 OR NOT EXISTS (
        SELECT 1 FROM usage_reports u JOIN devices d ON u.device_id=d.id
        WHERE d.revoked_at IS NULL AND d.usage_revision=6 AND u.consent_version='usage-v1'
          AND position(convert_to('Lectura', 'UTF8') IN u.ciphertext)=0
    ) OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='usage.erased')
      OR NOT EXISTS (SELECT 1 FROM audit_log WHERE action='usage.read') THEN
        RAISE EXCEPTION 'Missing encrypted usage, unlink removal or audit';
    END IF;
    IF EXISTS (SELECT 1 FROM tenants t LEFT JOIN subscriptions s ON t.id=s.tenant_id
               WHERE s.tenant_id IS NULL) THEN
        RAISE EXCEPTION 'Orphan tenant';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM user_invitations old_link
        JOIN user_invitations new_link ON new_link.user_id=old_link.user_id
            AND new_link.tenant_id=old_link.tenant_id AND new_link.id<>old_link.id
        JOIN audit_log a ON a.resource_id=old_link.id AND a.tenant_id=old_link.tenant_id
        WHERE old_link.revoked_at IS NOT NULL AND old_link.accepted_at IS NULL
            AND new_link.accepted_at IS NOT NULL AND new_link.revoked_at IS NULL
            AND a.action='platform.invitation.revoked'
    ) THEN
        RAISE EXCEPTION 'Missing invitation revocation, reissue or audit event';
    END IF;
    SELECT id INTO STRICT first_family FROM families LIMIT 1;
    INSERT INTO tenants(slug,name) VALUES ('restore-test','Restauración') RETURNING id INTO second_tenant;
    INSERT INTO subscriptions(tenant_id) VALUES(second_tenant);
    INSERT INTO users(email,display_name) VALUES ('restore@example.invalid','Prueba') RETURNING id INTO other_user;
    INSERT INTO tenant_users(tenant_id,user_id,role) VALUES (second_tenant,other_user,'guardian');
    BEGIN
        INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES(second_tenant,first_family,other_user);
        RAISE EXCEPTION 'Cross-tenant guardian accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO devices(tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
        VALUES(second_tenant,first_family,other_user,'Synthetic','1.0',decode('01','hex'),'pairing-v1');
        RAISE EXCEPTION 'Cross-tenant device accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
END $$;
SQL
[ "$before" = "$(snapshot "$POSTGRES_DB")" ] || { echo "Source changed during drill" >&2; exit 1; }
echo "Restore verified: schema, subscriptions, audit, revoked credentials, encrypted history, geofences and tenant isolation."
