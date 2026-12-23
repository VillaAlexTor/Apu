-- +goose Up
-- The retention ceiling is set before presenting the request to the phone.
-- For a pending request from an older version, choose the shortest window.
ALTER TABLE location_consents DROP CONSTRAINT location_history_consent;
UPDATE location_consents c SET history_days = least(coalesce(c.history_days, 7),
    CASE s.plan_code WHEN 'professional' THEN 90 WHEN 'family' THEN 30 ELSE 7 END)
FROM devices d JOIN subscriptions s ON d.tenant_id=s.tenant_id WHERE c.device_id=d.id;
ALTER TABLE location_consents ALTER COLUMN history_days SET NOT NULL;
ALTER TABLE location_consents ADD CONSTRAINT location_zone_consent
    CHECK (granted_at IS NOT NULL OR NOT allow_geofences);

-- Discard the last inferred state together with its source. Keep the user's
-- zone definition until it is removed or its authorization is withdrawn.
-- +goose StatementBegin
CREATE FUNCTION expire_geofence_state() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE geofences g SET last_at=NULL, inside=NULL FROM expired_samples e
     WHERE g.device_id=e.device_id AND g.consent_id=e.consent_id AND g.last_at=e.captured_at;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER expire_geofence_state AFTER DELETE ON location_samples
    REFERENCING OLD TABLE AS expired_samples FOR EACH STATEMENT EXECUTE FUNCTION expire_geofence_state();

-- +goose Down
DROP TRIGGER expire_geofence_state ON location_samples;
DROP FUNCTION expire_geofence_state();
ALTER TABLE location_consents DROP CONSTRAINT location_zone_consent;
ALTER TABLE location_consents ALTER COLUMN history_days DROP NOT NULL;
UPDATE location_consents SET history_days=NULL WHERE granted_at IS NULL;
ALTER TABLE location_consents ADD CONSTRAINT location_history_consent CHECK
    ((granted_at IS NOT NULL) = (history_days IS NOT NULL) AND (granted_at IS NOT NULL OR NOT allow_geofences));
