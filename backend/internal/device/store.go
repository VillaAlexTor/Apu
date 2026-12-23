package device

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Keep the assignment and the displayed consent recipients stable during the operation.
// A removed and re-created assignment cannot redeem its predecessor's code.
func authorize(ctx context.Context, tx pgx.Tx, actor family.Actor, familyID string, issued *time.Time) (Preview, error) {
	var p Preview
	if err := family.LockMember(ctx, tx, actor, family.ViewFamilies); err != nil {
		return p, err
	}
	err := tx.QueryRow(ctx, `SELECT t.name,f.name FROM families f JOIN tenants t ON t.id=f.tenant_id
        WHERE f.tenant_id=$1 AND f.id=$2 FOR SHARE`, actor.TenantID, familyID).Scan(&p.TenantName, &p.FamilyName)
	if err == nil && !actor.Allows(family.ManageFamilies) {
		var ok bool
		err = tx.QueryRow(ctx, `SELECT true FROM family_guardians WHERE tenant_id=$1 AND family_id=$2
            AND user_id=$3 AND ($4::timestamptz IS NULL OR created_at <= $4) FOR SHARE`,
			actor.TenantID, familyID, actor.UserID, issued).Scan(&ok)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return p, family.ErrNotFound
	}
	return p, err
}

func audit(ctx context.Context, tx pgx.Tx, actor family.Actor, kind, action, id string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,tenant_id,resource_type,action,resource_id)
        VALUES (NULLIF($1::text,'')::uuid,$2,$3,$4,$5)`, actor.UserID, actor.TenantID, kind, action, id)
	return err
}

func (store *Store) Issue(ctx context.Context, actor family.Actor, familyID string) (Code, error) {
	var c Code
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		if err := subscription.Require(ctx, tx, actor.TenantID, subscription.AddDevice); err != nil {
			return err
		}
		c.Code = newCode()
		selector, full, err := hashes(c.Code)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM pairing_codes WHERE tenant_id=$1 AND
            (expires_at<=clock_timestamp() OR (family_id=$2 AND issuer_id=$3))`, actor.TenantID, familyID, actor.UserID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO pairing_codes(tenant_id,family_id,issuer_id,issuer_role,selector_hash,code_hash)
            VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text,expires_at`,
			actor.TenantID, familyID, actor.UserID, actor.Role, selector, full).Scan(&c.ID, &c.ExpiresAt)
		if err != nil {
			return err
		}
		c.ExpiresAt = c.ExpiresAt.UTC()
		return audit(ctx, tx, actor, "pairing", "pairing.issued", c.ID)
	})
	if err != nil {
		return Code{}, err
	}
	return c, nil
}

func (store *Store) Pending(ctx context.Context, actor family.Actor, familyID, id string) (bool, error) {
	var active bool
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		if err := subscription.Require(ctx, tx, actor.TenantID, subscription.Write); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pairing_codes WHERE tenant_id=$1 AND family_id=$2
            AND id=$3 AND issuer_id=$4 AND issuer_role=$5 AND attempts<5 AND expires_at>clock_timestamp())`,
			actor.TenantID, familyID, id, actor.UserID, actor.Role).Scan(&active)
	})
	return active, err
}

func (store *Store) Cancel(ctx context.Context, actor family.Actor, familyID, id string) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `DELETE FROM pairing_codes WHERE tenant_id=$1 AND family_id=$2 AND id=$3
            AND (issuer_id=$4 OR $5)`, actor.TenantID, familyID, id, actor.UserID, actor.Allows(family.ManageFamilies))
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		return audit(ctx, tx, actor, "pairing", "pairing.cancelled", id)
	})
}

type pending struct {
	Preview
	actor     family.Actor
	familyID  string
	createdAt time.Time
}

// Invalid attempts must commit without committing a failed registration. Both
// preview and confirmation share a five-attempt budget and a single expiry.
func (store *Store) useCode(ctx context.Context, code string, confirm *Confirmation) (Preview, Device, error) {
	selector, full, err := hashes(code)
	if err != nil {
		return Preview{}, Device{}, err
	}
	var result Device
	var p pending
	rejected := false
	err = pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id::text,tenant_id::text,family_id::text,issuer_id::text,issuer_role,created_at
            FROM pairing_codes WHERE selector_hash=$1 AND code_hash=$2 AND attempts<5 AND expires_at>clock_timestamp()`,
			selector, full).Scan(&p.PairingID, &p.actor.TenantID, &p.familyID, &p.actor.UserID, &p.actor.Role, &p.createdAt)
		if errors.Is(err, pgx.ErrNoRows) {
			rejected = true
			return reject(ctx, tx, selector)
		}
		if err != nil {
			return err
		}
		names, err := authorize(ctx, tx, p.actor, p.familyID, &p.createdAt)
		if errors.Is(err, family.ErrNotFound) || errors.Is(err, family.ErrForbidden) {
			return ErrCode
		}
		if err != nil {
			return err
		}
		if err := subscription.Require(ctx, tx, p.actor.TenantID, subscription.AddDevice); err != nil {
			return err
		}
		p.TenantName, p.FamilyName, p.ConsentVersion = names.TenantName, names.FamilyName, ConsentVersion
		var previous []byte
		err = tx.QueryRow(ctx, `SELECT expires_at,preview_hash FROM pairing_codes
            WHERE id=$1 AND attempts<5 AND expires_at>clock_timestamp() FOR UPDATE`, p.PairingID).Scan(&p.ExpiresAt, &previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCode
		}
		if err != nil {
			return err
		}
		p.ExpiresAt = p.ExpiresAt.UTC()
		if previous != nil && !bytes.Equal(previous, p.hash()) {
			return ErrCode
		}
		if confirm == nil {
			_, err = tx.Exec(ctx, "UPDATE pairing_codes SET preview_hash=$2 WHERE id=$1", p.PairingID, p.hash())
			return err
		}
		if previous == nil || confirm.PairingID != p.PairingID || !confirm.verified() {
			rejected = true
			return reject(ctx, tx, selector)
		}
		// A successful use removes the hash. Rollback restores it if registration or audit fails.
		tag, err := tx.Exec(ctx, `DELETE FROM pairing_codes WHERE id=$1 AND expires_at>clock_timestamp()`, p.PairingID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrCode
		}
		// The phone knows this ID before confirmation. If the reply is lost it
		// can check status with its key without ever replaying a pairing code.
		result, err = scanDevice(tx.QueryRow(ctx, `INSERT INTO devices
            (tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version,id)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (public_key) DO NOTHING RETURNING `+columns,
			p.actor.TenantID, p.familyID, p.actor.UserID, confirm.Alias, confirm.AppVersion, confirm.PublicKey, ConsentVersion, p.PairingID))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		result.FamilyName, result.TenantName = p.FamilyName, p.TenantName
		return audit(ctx, tx, p.actor, "device", "device.paired", result.ID)
	})
	if err != nil {
		return Preview{}, Device{}, err
	}
	if rejected {
		return Preview{}, Device{}, ErrCode
	}
	return p.Preview, result, nil
}

func reject(ctx context.Context, tx pgx.Tx, selector []byte) error {
	_, err := tx.Exec(ctx, `WITH failed AS (
        UPDATE pairing_codes SET attempts=attempts+1 WHERE selector_hash=$1 AND attempts<5 AND expires_at>clock_timestamp()
        RETURNING tenant_id,id,attempts
    ) INSERT INTO audit_log(tenant_id,resource_type,action,resource_id)
        SELECT tenant_id,'pairing','pairing.locked',id FROM failed WHERE attempts=5`, selector)
	return err
}

func (store *Store) Preview(ctx context.Context, code string) (Preview, error) {
	p, _, err := store.useCode(ctx, code, nil)
	return p, err
}

func (store *Store) Confirm(ctx context.Context, c Confirmation) (Device, error) {
	if !c.valid() {
		return Device{}, ErrConsent
	}
	_, d, err := store.useCode(ctx, c.Code, &c)
	return d, err
}
