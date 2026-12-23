-- +goose Up
ALTER TABLE location_consents ADD COLUMN allow_geofences BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE location_consents ADD COLUMN history_days SMALLINT CHECK (history_days BETWEEN 1 AND 90);
UPDATE location_consents c SET history_days=CASE s.plan_code WHEN 'professional' THEN 90 WHEN 'family' THEN 30 ELSE 7 END
FROM devices d JOIN subscriptions s ON s.tenant_id=d.tenant_id WHERE c.device_id=d.id AND c.granted_at IS NOT NULL;
ALTER TABLE location_consents ADD CONSTRAINT location_history_consent CHECK
    ((granted_at IS NOT NULL) = (history_days IS NOT NULL) AND (granted_at IS NOT NULL OR NOT allow_geofences));

CREATE TABLE geofences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id UUID NOT NULL,
    consent_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    ciphertext BYTEA NOT NULL CHECK (octet_length(ciphertext) BETWEEN 29 AND 1024),
    last_at TIMESTAMPTZ,
    inside BOOLEAN,
    CHECK ((last_at IS NULL) = (inside IS NULL)),
    FOREIGN KEY(device_id,consent_id) REFERENCES location_consents(device_id,id),
    UNIQUE(id,device_id,consent_id)
);
CREATE INDEX geofences_active_idx ON geofences(device_id,consent_id);
ALTER TABLE location_samples ADD CONSTRAINT location_event_scope UNIQUE(device_id,consent_id,event_id);
CREATE TABLE geofence_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    fence_id UUID NOT NULL,
    device_id UUID NOT NULL,
    consent_id UUID NOT NULL,
    event_id UUID NOT NULL,
    entered BOOLEAN NOT NULL,
    UNIQUE(fence_id,event_id),
    FOREIGN KEY(fence_id,device_id,consent_id) REFERENCES geofences(id,device_id,consent_id) ON DELETE CASCADE,
    FOREIGN KEY(device_id,consent_id,event_id) REFERENCES location_samples(device_id,consent_id,event_id) ON DELETE CASCADE
);
CREATE INDEX geofence_sample_idx ON geofence_events(device_id,consent_id,event_id);

-- +goose StatementBegin
CREATE FUNCTION close_location_geofences() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM geofences WHERE device_id=NEW.device_id AND consent_id=NEW.id;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER close_location_geofences AFTER UPDATE OF revoked_at ON location_consents
FOR EACH ROW WHEN (NEW.revoked_at IS NOT NULL AND OLD.revoked_at IS NULL) EXECUTE FUNCTION close_location_geofences();

-- +goose Down
DROP TRIGGER close_location_geofences ON location_consents;
DROP FUNCTION close_location_geofences();
DROP TABLE geofence_events;
ALTER TABLE location_samples DROP CONSTRAINT location_event_scope;
DROP TABLE geofences;
ALTER TABLE location_consents DROP CONSTRAINT location_history_consent;
ALTER TABLE location_consents DROP COLUMN history_days;
ALTER TABLE location_consents DROP COLUMN allow_geofences;
