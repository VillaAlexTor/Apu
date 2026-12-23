-- +goose Up
-- A proposal is not a command. It expires independently of local preferences.
ALTER TABLE devices ADD COLUMN limit_revision bigint NOT NULL DEFAULT 1 CHECK (limit_revision > 0);
CREATE TABLE limit_proposals (
    device_id uuid PRIMARY KEY REFERENCES devices(id),
    issuer_id uuid NOT NULL REFERENCES users(id),
    issuer_role text NOT NULL CHECK (issuer_role IN ('tenant_owner','tenant_admin','guardian')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '24 hours',
    ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) = 39)
);
CREATE INDEX limit_proposals_expiry ON limit_proposals(expires_at);
-- +goose StatementBegin
CREATE FUNCTION clear_unlinked_proposal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM limit_proposals WHERE device_id=NEW.id;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER clear_unlinked_proposal AFTER UPDATE OF revoked_at ON devices
FOR EACH ROW WHEN (NEW.revoked_at IS NOT NULL AND OLD.revoked_at IS NULL)
EXECUTE FUNCTION clear_unlinked_proposal();

-- +goose Down
DROP TRIGGER clear_unlinked_proposal ON devices;
DROP FUNCTION clear_unlinked_proposal();
DROP TABLE limit_proposals;
ALTER TABLE devices DROP COLUMN limit_revision;
