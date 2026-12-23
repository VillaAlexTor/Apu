package family

import (
	"context"
	"errors"
	"fmt"

	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

const eligibleGuardian = `m.role = 'guardian' AND m.status = 'active'
	AND u.status = 'active' AND u.platform_role IS NULL`

func checkFamily(ctx context.Context, tx pgx.Tx, tenantID, familyID string) error {
	var ok bool
	err := tx.QueryRow(ctx, `
		SELECT true FROM families WHERE tenant_id = $1 AND id = $2
	`, tenantID, familyID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// With no family selected, only eligible guardians are returned. Existing links
// remain visible to administrators so they can also revoke a suspended tutor.
func (store *Store) Guardians(ctx context.Context, actor Actor, familyID string) ([]Guardian, error) {
	var items []Guardian
	err := store.withAccess(ctx, actor, ManageFamilies, func(tx pgx.Tx) error {
		if familyID != "" {
			if err := checkFamily(ctx, tx, actor.TenantID, familyID); err != nil {
				return err
			}
		}

		rows, err := tx.Query(ctx, `
			SELECT u.id::text, u.display_name, (`+eligibleGuardian+`) AS active
			FROM tenant_users m
			JOIN users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND (
				($2::text = '' AND `+eligibleGuardian+`) OR EXISTS (
					SELECT 1 FROM family_guardians g
					WHERE g.tenant_id = m.tenant_id AND g.user_id = m.user_id
					  AND g.family_id = NULLIF($2::text, '')::uuid
				)
			)
			ORDER BY u.display_name, u.id
		`, actor.TenantID, familyID)
		if err != nil {
			return fmt.Errorf("list guardians: %w", err)
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Guardian])
		return err
	})
	return items, err
}

func (store *Store) SetGuardian(ctx context.Context, actor Actor, familyID, userID string, assigned bool) error {
	return store.withAccess(ctx, actor, ManageFamilies, func(tx pgx.Tx) error {
		if err := checkFamily(ctx, tx, actor.TenantID, familyID); err != nil {
			return err
		}
		if assigned {
			if err := subscription.Require(ctx, tx, actor.TenantID, subscription.Write); err != nil {
				return err
			}
			var ok bool
			err := tx.QueryRow(ctx, `
				SELECT true FROM tenant_users m
				JOIN users u ON u.id = m.user_id
				WHERE m.tenant_id = $1 AND m.user_id = $2 AND `+eligibleGuardian+`
				FOR SHARE
			`, actor.TenantID, userID).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("check guardian membership: %w", err)
			}
		}

		query := `DELETE FROM family_guardians WHERE tenant_id = $1 AND family_id = $2 AND user_id = $3`
		action := "family.guardian.unassigned"
		if assigned {
			query = `INSERT INTO family_guardians (tenant_id, family_id, user_id)
				VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
			action = "family.guardian.assigned"
		}
		result, err := tx.Exec(ctx, query, actor.TenantID, familyID, userID)
		if err != nil {
			return fmt.Errorf("update family guardian: %w", err)
		}
		if result.RowsAffected() == 0 {
			return nil
		}
		if !assigned {
			if _, err := tx.Exec(ctx, `DELETE FROM pairing_codes
				WHERE tenant_id=$1 AND family_id=$2 AND issuer_id=$3 AND issuer_role='guardian'`,
				actor.TenantID, familyID, userID); err != nil {
				return fmt.Errorf("invalidate pairing codes: %w", err)
			}
		}
		return audit(ctx, tx, actor, action, familyID, userID)
	})
}
