-- +goose Up
-- A report is a one-time disclosure, not permission to collect future activity.
-- Change the revision after every write or erasure so a delayed upload cannot
-- silently bring back a report that the user has withdrawn.
ALTER TABLE devices ADD COLUMN usage_revision BIGINT NOT NULL DEFAULT 1 CHECK (usage_revision > 0);
CREATE TABLE usage_reports (
    device_id UUID NOT NULL REFERENCES devices(id),
    day DATE NOT NULL,
    report_id UUID NOT NULL,
    consent_version TEXT NOT NULL CHECK (consent_version='usage-v1'),
    shared_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    ciphertext BYTEA NOT NULL CHECK (octet_length(ciphertext) BETWEEN 29 AND 8220),
    PRIMARY KEY (device_id, day),
    UNIQUE (device_id, report_id)
);
CREATE INDEX usage_reports_expiry ON usage_reports(day);

-- +goose StatementBegin
CREATE FUNCTION erase_unlinked_usage() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM usage_reports WHERE device_id=NEW.id;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER erase_unlinked_usage AFTER UPDATE OF revoked_at ON devices
FOR EACH ROW WHEN (NEW.revoked_at IS NOT NULL AND OLD.revoked_at IS NULL)
EXECUTE FUNCTION erase_unlinked_usage();

-- +goose Down
DROP TRIGGER erase_unlinked_usage ON devices;
DROP FUNCTION erase_unlinked_usage();
DROP TABLE usage_reports;
ALTER TABLE devices DROP COLUMN usage_revision;
