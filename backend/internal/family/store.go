package family

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// LockMember keeps the authorization decision valid until the operation and its audit commit.
func LockMember(ctx context.Context, tx pgx.Tx, actor Actor, permission Permission) error {
	if !actor.Allows(permission) {
		return ErrForbidden
	}
	var ok bool
	err := tx.QueryRow(ctx, `
			SELECT true FROM tenant_users m
			JOIN tenants t ON t.id = m.tenant_id
			JOIN users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND m.user_id = $2 AND m.role = $3
			  AND m.status = 'active' AND t.status = 'active'
			  AND u.status = 'active' AND u.platform_role IS NULL
			FOR SHARE
		`, actor.TenantID, actor.UserID, actor.Role).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("check family membership: %w", err)
	}
	return nil
}

func (store *Store) withAccess(ctx context.Context, actor Actor, permission Permission, run func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if err := LockMember(ctx, tx, actor, permission); err != nil {
			return err
		}
		// Administrators retain the directory to revoke assignments, even after expiry.
		if !actor.Allows(ManageFamilies) {
			if err := subscription.Require(ctx, tx, actor.TenantID, subscription.Read); err != nil {
				return err
			}
		}
		return run(tx)
	})
}

const familyColumns = `id::text, tenant_id::text, name, created_at, updated_at`

const visibleFamilies = `
	SELECT ` + familyColumns + ` FROM families f
	WHERE f.tenant_id = $1 AND ($2 OR EXISTS (
		SELECT 1 FROM family_guardians g
		WHERE g.tenant_id = f.tenant_id AND g.family_id = f.id AND g.user_id = $3
	))`

func scanFamily(row pgx.Row) (Family, error) {
	var f Family
	err := row.Scan(&f.ID, &f.TenantID, &f.Name, &f.CreatedAt, &f.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Family{}, ErrNotFound
	}
	f.CreatedAt, f.UpdatedAt = f.CreatedAt.UTC(), f.UpdatedAt.UTC()
	return f, err
}

func (store *Store) List(ctx context.Context, actor Actor) ([]Family, error) {
	var items []Family
	err := store.withAccess(ctx, actor, ViewFamilies, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, visibleFamilies+" ORDER BY f.name, f.id",
			actor.TenantID, actor.Allows(ManageFamilies), actor.UserID)
		if err != nil {
			return fmt.Errorf("list families: %w", err)
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Family, error) {
			return scanFamily(row)
		})
		return err
	})
	return items, err
}

func (store *Store) Get(ctx context.Context, actor Actor, id string) (Family, error) {
	var f Family
	err := store.withAccess(ctx, actor, ViewFamilies, func(tx pgx.Tx) error {
		var err error
		f, err = scanFamily(tx.QueryRow(ctx, visibleFamilies+" AND f.id = $4",
			actor.TenantID, actor.Allows(ManageFamilies), actor.UserID, id))
		return err
	})
	return f, err
}

func (store *Store) Create(ctx context.Context, actor Actor, name, key string) (Family, bool, error) {
	var keyHash, nameHash []byte
	if key != "" {
		k, n := sha256.Sum256([]byte(key)), sha256.Sum256([]byte(name))
		keyHash, nameHash = k[:], n[:]
	}

	var f Family
	var created bool
	err := store.withAccess(ctx, actor, ManageFamilies, func(tx pgx.Tx) error {
		var err error
		f, err = scanFamily(tx.QueryRow(ctx, `
			INSERT INTO families (tenant_id, created_by, name, create_key_hash, create_name_hash)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, created_by, create_key_hash) DO NOTHING
			RETURNING `+familyColumns, actor.TenantID, actor.UserID, name, keyHash, nameHash))
		if errors.Is(err, ErrNotFound) {
			// A separate statement sees the winner of a concurrent insert.
			f, err = scanFamily(tx.QueryRow(ctx, `
				SELECT `+familyColumns+` FROM families
				WHERE tenant_id = $1 AND created_by = $2 AND create_key_hash = $3 AND create_name_hash = $4
			`, actor.TenantID, actor.UserID, keyHash, nameHash))
			if errors.Is(err, ErrNotFound) {
				return ErrKeyConflict
			}
			return err
		}
		if err != nil {
			return fmt.Errorf("create family: %w", err)
		}
		if err := subscription.Require(ctx, tx, actor.TenantID, subscription.AddFamily); err != nil {
			return err
		}
		created = true
		return audit(ctx, tx, actor, "family.created", f.ID, "")
	})
	if err != nil {
		return Family{}, false, err
	}
	return f, created, nil
}

func (store *Store) Rename(ctx context.Context, actor Actor, id, name string) (Family, error) {
	var f Family
	err := store.withAccess(ctx, actor, ManageFamilies, func(tx pgx.Tx) error {
		var err error
		f, err = scanFamily(tx.QueryRow(ctx, "SELECT "+familyColumns+" FROM families WHERE tenant_id = $1 AND id = $2 FOR UPDATE",
			actor.TenantID, id))
		if err != nil {
			return err
		}
		if err := subscription.Require(ctx, tx, actor.TenantID, subscription.Write); err != nil {
			return err
		}
		if f.Name == name {
			return nil
		}
		f, err = scanFamily(tx.QueryRow(ctx, `
			UPDATE families SET name = $3, updated_at = now()
			WHERE tenant_id = $1 AND id = $2 RETURNING `+familyColumns, actor.TenantID, id, name))
		if err != nil {
			return fmt.Errorf("rename family: %w", err)
		}
		// A code must identify the same family name throughout consent.
		if _, err := tx.Exec(ctx, `DELETE FROM pairing_codes WHERE tenant_id=$1 AND family_id=$2`,
			actor.TenantID, id); err != nil {
			return fmt.Errorf("invalidate renamed family pairing codes: %w", err)
		}
		return audit(ctx, tx, actor, "family.renamed", id, "")
	})
	return f, err
}

func audit(ctx context.Context, tx pgx.Tx, actor Actor, action, familyID, guardianID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, tenant_id, action, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, 'family', $4,
			CASE WHEN $5::text = '' THEN '{}'::jsonb ELSE jsonb_build_object('guardianId', $5::text) END)
	`, actor.UserID, actor.TenantID, action, familyID, guardianID)
	if err != nil {
		return fmt.Errorf("audit family change: %w", err)
	}
	return nil
}
