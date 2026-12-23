package device

import (
	"context"
	"errors"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

const columns = `id::text,family_id::text,alias,app_version,paired_at`

func scanDevice(row pgx.Row) (Device, error) {
	var d Device
	err := row.Scan(&d.ID, &d.FamilyID, &d.Alias, &d.AppVersion, &d.PairedAt)
	d.PairedAt = d.PairedAt.UTC()
	d.Modules = []string{}
	return d, err
}

func (store *Store) List(ctx context.Context, actor family.Actor, familyID string) ([]Device, error) {
	var items []Device
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		if !actor.Allows(family.ManageFamilies) {
			if err := subscription.Require(ctx, tx, actor.TenantID, subscription.Read); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+columns+` FROM devices WHERE tenant_id=$1 AND family_id=$2
            AND revoked_at IS NULL ORDER BY alias,id`, actor.TenantID, familyID)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Device, error) { return scanDevice(row) })
		if err != nil || len(items) == 0 {
			return err
		}
		return appendLocationStates(ctx, tx, items)
	})
	return items, err
}

func (store *Store) Revoke(ctx context.Context, actor family.Actor, familyID, id string) error {
	if !actor.Allows(family.ManageFamilies) {
		return family.ErrForbidden
	}
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		return revoke(ctx, tx, actor, familyID, id, "device.revoked")
	})
}

func revoke(ctx context.Context, tx pgx.Tx, actor family.Actor, familyID, id, action string) error {
	tag, err := tx.Exec(ctx, `UPDATE devices SET revoked_at=clock_timestamp(),public_key=NULL
        WHERE tenant_id=$1 AND family_id=$2 AND id=$3 AND revoked_at IS NULL`, actor.TenantID, familyID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return family.ErrNotFound
	}
	if _, err := tx.Exec(ctx, "DELETE FROM device_nonces WHERE device_id=$1", id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE location_consents SET revoked_at=clock_timestamp() WHERE device_id=$1 AND revoked_at IS NULL", id); err != nil {
		return err
	}
	return audit(ctx, tx, actor, "device", action, id)
}

// Only the installation may check its association or disconnect itself.
// These two operations remain available even when the plan expires.
func (store *Store) Signed(ctx context.Context, id, action string, proof Proof) (Device, error) {
	if action != "disconnect" && action != "status" {
		return Device{}, ErrProof
	}
	var d Device
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		var key []byte
		var tenant string
		err := tx.QueryRow(ctx, `SELECT tenant_id::text,public_key FROM devices
            WHERE id=$1 AND revoked_at IS NULL FOR UPDATE`, id).Scan(&tenant, &key)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProof
		}
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if !proof.verified(key, id, action, now) {
			return ErrProof
		}
		if err := consumeNonce(ctx, tx, id, proof.Nonce, now); err != nil {
			return err
		}
		d, err = scanDevice(tx.QueryRow(ctx, "SELECT "+columns+" FROM devices WHERE id=$1", id))
		if err != nil {
			return err
		}
		if action == "disconnect" {
			return revoke(ctx, tx, family.Actor{TenantID: tenant}, d.FamilyID, id, "device.disconnected")
		}
		d.Location, err = locationStatus(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if d.Location.State == "active" {
			d.Modules = []string{"location"}
		}
		d.Usage = &UsageStatus{Available: d.Location.State != "paused"}
		err = tx.QueryRow(ctx, `SELECT usage_revision,EXISTS(SELECT 1 FROM usage_reports
            WHERE device_id=$1 AND day >= (now() AT TIME ZONE 'America/La_Paz')::date - 6)
            FROM devices WHERE id=$1 AND revoked_at IS NULL`, id).Scan(&d.Usage.Revision, &d.Usage.HasReports)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT f.name,t.name FROM families f JOIN tenants t ON t.id=f.tenant_id
            WHERE f.tenant_id=$1 AND f.id=$2`, tenant, d.FamilyID).Scan(&d.FamilyName, &d.TenantName)
	})
	if err != nil {
		return Device{}, err
	}
	return d, nil
}

func consumeNonce(ctx context.Context, tx pgx.Tx, id, nonce string, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM device_nonces WHERE device_id=$1 AND expires_at < $2`, id, now); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO device_nonces(device_id,nonce,expires_at) VALUES ($1,$2,$3)
            ON CONFLICT DO NOTHING`, id, nonce, now.Add(11*time.Minute))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrProof
	}
	return nil
}
