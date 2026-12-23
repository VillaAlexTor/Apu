package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool       *pgxpool.Pool
	grace      time.Duration
	simulation bool
}

func NewStore(pool *pgxpool.Pool, grace time.Duration, simulation bool) *Store {
	return &Store{pool: pool, grace: grace, simulation: simulation}
}

func authorize(ctx context.Context, tx pgx.Tx, actor Actor) error {
	var ok bool
	var err error
	switch actor.Role {
	case "platform_admin":
		// Lock the tenant before the subscription, as in invitation creation.
		err = tx.QueryRow(ctx, "SELECT true FROM tenants WHERE id = $1 FOR SHARE", actor.TenantID).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT true FROM users
            WHERE id = $1 AND platform_role = 'platform_admin' AND status = 'active'
            FOR SHARE`, actor.UserID).Scan(&ok)
	case "tenant_owner", "tenant_admin":
		err = tx.QueryRow(ctx, `SELECT true FROM tenant_users m
            JOIN users u ON u.id = m.user_id
            JOIN tenants t ON t.id = m.tenant_id
            WHERE m.tenant_id = $1 AND m.user_id = $2 AND m.role = $3 AND m.status = 'active'
              AND u.platform_role IS NULL AND u.status = 'active' AND t.status = 'active'
            FOR SHARE`, actor.TenantID, actor.UserID, actor.Role).Scan(&ok)
	default:
		return ErrForbidden
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrForbidden
	}
	return err
}

func load(ctx context.Context, tx pgx.Tx, tenantID string, exclusive bool) (Snapshot, error) {
	var s Snapshot
	var code string
	lock := " FOR SHARE"
	if exclusive {
		lock = " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, `SELECT tenant_id::text, plan_code, status, paused, period_start, period_end,
        grace_until, version, updated_at FROM subscriptions WHERE tenant_id = $1`+lock, tenantID).
		Scan(&s.TenantID, &code, &s.Status, &s.Paused, &s.PeriodStart, &s.PeriodEnd, &s.GraceUntil, &s.Version, &s.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	if err != nil {
		return s, fmt.Errorf("load subscription: %w", err)
	}
	s.PeriodStart, s.PeriodEnd, s.UpdatedAt = s.PeriodStart.UTC(), s.PeriodEnd.UTC(), s.UpdatedAt.UTC()
	if s.GraceUntil != nil {
		utc := s.GraceUntil.UTC()
		s.GraceUntil = &utc
	}
	s.Plan, err = planByCode(code)
	return s, err
}

// ReservedSeat is shared by the platform directory and transactional plan checks.
// An expired invitation must not consume a slot or silently activate later.
const ReservedSeat = `(tenant_users.status IN ('active','suspended') OR (
    tenant_users.status='invited' AND EXISTS (
        SELECT 1 FROM user_invitations inv
        WHERE inv.tenant_id=tenant_users.tenant_id AND inv.user_id=tenant_users.user_id
          AND inv.revoked_at IS NULL AND inv.accepted_at IS NULL AND inv.expires_at > statement_timestamp()
    )
))`

func usage(ctx context.Context, tx pgx.Tx, tenantID string) (Usage, error) {
	var u Usage
	err := tx.QueryRow(ctx, `SELECT
        (SELECT count(*) FROM tenant_users WHERE tenant_id = $1 AND `+ReservedSeat+`),
        (SELECT count(*) FROM families WHERE tenant_id = $1),
        (SELECT count(*) FROM devices WHERE tenant_id = $1 AND revoked_at IS NULL),
        (SELECT count(*) FROM geofences g JOIN devices d ON d.id=g.device_id WHERE d.tenant_id=$1)`, tenantID).Scan(&u.Users, &u.Families, &u.Devices, &u.Geofences)
	return u, err
}

func (store *Store) Get(ctx context.Context, actor Actor) (Snapshot, error) {
	return store.run(ctx, actor, "", nil, nil)
}

func (store *Store) Change(ctx context.Context, actor Actor, change Change) (Snapshot, error) {
	if change.Action == "cancel" {
		if actor.Role != "tenant_owner" {
			return Snapshot{}, ErrForbidden
		}
	} else if actor.Role != "platform_admin" {
		return Snapshot{}, ErrForbidden
	}
	if change.Action == "" {
		return Snapshot{}, ErrInvalid
	}
	return store.run(ctx, actor, change.Action, nil, func(_ pgx.Tx, s *Snapshot, now time.Time) (bool, error) {
		return true, s.change(change, now)
	})
}

type mutation func(pgx.Tx, *Snapshot, time.Time) (bool, error)

func (store *Store) run(ctx context.Context, actor Actor, action string, payment *Payment, update mutation) (Snapshot, error) {
	var result Snapshot
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if err := authorize(ctx, tx, actor); err != nil {
			return err
		}
		s, err := load(ctx, tx, actor.TenantID, update != nil)
		if err != nil {
			return err
		}
		s.Usage, err = usage(ctx, tx, s.TenantID)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		if update != nil {
			before := s
			changed, err := update(tx, &s, now)
			if err != nil {
				return err
			}
			if changed {
				s.UpdatedAt = now
				s.Version++
				if err := save(ctx, tx, actor, action, before, s, payment); err != nil {
					return err
				}
			}
		}
		s.Plans = slices.Clone(catalog)
		s.SimulationEnabled = store.simulation && actor.Role == "platform_admin"
		if s.SimulationEnabled {
			s.RecentSimulations, err = recentSimulations(ctx, tx, s.TenantID)
			if err != nil {
				return fmt.Errorf("list recent simulations: %w", err)
			}
		}
		s.CanCancel = actor.Role == "tenant_owner" && s.cancellable(now)
		result = s.effective(now)
		return nil
	})
	if err != nil {
		return Snapshot{}, err
	}
	return result, nil
}

func recentSimulations(ctx context.Context, tx pgx.Tx, tenantID string) ([]SimulationRecord, error) {
	// Versions are serialized on the subscription row, even when a transaction
	// that started earlier had to wait. Timestamps alone do not order commits.
	rows, err := tx.Query(ctx, `SELECT event_id::text,outcome,amount_minor,currency,created_at
		FROM simulated_payments WHERE tenant_id=$1 ORDER BY expected_version DESC LIMIT 10`, tenantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SimulationRecord])
}

func save(ctx context.Context, tx pgx.Tx, actor Actor, action string, before, after Snapshot, payment *Payment) error {
	_, err := tx.Exec(ctx, `UPDATE subscriptions
        SET plan_code=$2, status=$3, paused=$4, period_start=$5, period_end=$6,
            grace_until=$7, version=$8, updated_at=$9 WHERE tenant_id=$1`,
		after.TenantID, after.Plan.Code, after.Status, after.Paused, after.PeriodStart,
		after.PeriodEnd, after.GraceUntil, after.Version, after.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update subscription: %w", err)
	}
	// Do not resurrect expired locations on an upgrade before the next purge.
	// This also shortens pending requests and closed, still retained grants.
	if after.Plan.HistoryDays < before.Plan.HistoryDays {
		if _, err := tx.Exec(ctx, `UPDATE location_consents c SET history_days=$2
            FROM devices d WHERE d.id=c.device_id AND d.tenant_id=$1 AND c.history_days>$2`,
			after.TenantID, after.Plan.HistoryDays); err != nil {
			return fmt.Errorf("reduce location retention: %w", err)
		}
	}
	// A pending code must not survive a pause or a lapse followed by renewal.
	if after.Paused || before.effective(after.UpdatedAt).Access != "full" {
		if _, err := tx.Exec(ctx, `DELETE FROM pairing_codes WHERE tenant_id=$1`, after.TenantID); err != nil {
			return fmt.Errorf("invalidate subscription pairing codes: %w", err)
		}
	}
	metadata := map[string]any{
		"previousPlan": before.Plan.Code, "plan": after.Plan.Code,
		"previousStatus": before.Status, "status": after.Status, "paused": after.Paused,
		"periodEnd": after.PeriodEnd, "effectiveAt": after.UpdatedAt, "version": after.Version,
		"priceMinor": nil, "currency": nil,
	}
	if payment != nil {
		metadata["eventId"], metadata["amountMinor"], metadata["currency"] = payment.EventID, payment.AmountMinor, payment.Currency
	}
	meta, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_log (actor_user_id,tenant_id,action,resource_type,resource_id,metadata)
        VALUES ($1,$2,$3,'subscription',$2,$4)`, actor.UserID, after.TenantID, "subscription."+action, meta)
	if err != nil {
		return fmt.Errorf("audit subscription: %w", err)
	}
	return nil
}

// Simulate is an operator-only local adapter. It cannot charge a payment method.
// Only an exact retry is accepted. Return current state, never replay old benefits.
func (store *Store) Simulate(ctx context.Context, actor Actor, p Payment) (Snapshot, error) {
	if actor.Role != "platform_admin" {
		return Snapshot{}, ErrForbidden
	}
	if !store.simulation {
		return Snapshot{}, ErrNotFound
	}
	if !p.valid() {
		return Snapshot{}, ErrInvalid
	}
	return store.run(ctx, actor, "simulation_"+p.Outcome, &p, func(tx pgx.Tx, s *Snapshot, now time.Time) (bool, error) {
		var matches bool
		err := tx.QueryRow(ctx, `SELECT tenant_id=$2 AND actor_user_id=$3 AND expected_version=$4
            AND outcome=$5 AND amount_minor=$6 AND currency=$7
            FROM simulated_payments WHERE event_id=$1`,
			p.EventID, s.TenantID, actor.UserID, p.Version, p.Outcome, p.AmountMinor, p.Currency).Scan(&matches)
		if err == nil {
			if !matches {
				return false, ErrEventConflict
			}
			return false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		if p.Outcome == "approved" && s.Status == "past_due" {
			// A failed first payment and a failed renewal both show past_due.
			// Only an already paid period has days to carry forward.
			var previouslyPaid bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (
				SELECT 1 FROM simulated_payments WHERE tenant_id=$1 AND outcome='approved'
			)`, s.TenantID).Scan(&previouslyPaid); err != nil {
				return false, fmt.Errorf("check prior simulated payments: %w", err)
			}
			if !previouslyPaid {
				s.Status = "trial"
			}
		}
		if err := s.payment(p, now, store.grace); err != nil {
			return false, err
		}
		result, err := tx.Exec(ctx, `INSERT INTO simulated_payments
            (event_id,tenant_id,actor_user_id,expected_version,outcome,amount_minor,currency)
            VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
			p.EventID, s.TenantID, actor.UserID, p.Version, p.Outcome, p.AmountMinor, p.Currency)
		if err != nil {
			return false, err
		}
		if result.RowsAffected() != 1 {
			return false, ErrEventConflict
		}
		return true, nil
	})
}
