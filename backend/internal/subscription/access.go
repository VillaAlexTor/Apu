package subscription

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Operation int

const (
	Read Operation = iota
	Write
	AddUser
	AddFamily
	AddDevice
	AddGeofence
)

// Lock the same row as plan changes. Capacity checks must use a new statement
// after obtaining the lock so they see a concurrent winner at READ COMMITTED.
// AddFamily runs after a successful insert, keeping idempotent retries free.
func Require(ctx context.Context, tx pgx.Tx, tenantID string, op Operation) error {
	capacity := op == AddUser || op == AddFamily || op == AddDevice || op == AddGeofence
	// Zone operations already hold a device lock. Serialize creators by
	// tenant without upgrading the shared plan lock held by history reads.
	if op == AddGeofence {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 1776))", tenantID); err != nil {
			return err
		}
	}
	s, err := authorizedPlan(ctx, tx, tenantID, op, capacity && op != AddGeofence)
	if err != nil {
		return err
	}
	if !capacity {
		return nil
	}
	used, err := usage(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	if op == AddUser && used.Users >= s.Plan.Users {
		return ErrUserLimit
	}
	if op == AddFamily && used.Families > s.Plan.Families {
		return ErrFamilyLimit
	}
	if op == AddDevice && used.Devices >= s.Plan.Devices {
		return ErrDeviceLimit
	}
	if op == AddGeofence && used.Geofences >= s.Plan.Geofences {
		return ErrGeofenceLimit
	}
	return nil
}

// HistoryDays uses the same locked subscription for access and retention.
func HistoryDays(ctx context.Context, tx pgx.Tx, tenantID string, op Operation) (int, error) {
	s, err := authorizedPlan(ctx, tx, tenantID, op, false)
	if err != nil {
		return 0, err
	}
	return s.Plan.HistoryDays, nil
}

func authorizedPlan(ctx context.Context, tx pgx.Tx, tenantID string, op Operation, capacity bool) (Snapshot, error) {
	s, err := load(ctx, tx, tenantID, capacity)
	if errors.Is(err, ErrNotFound) {
		return Snapshot{}, ErrInactive
	}
	if err != nil {
		return Snapshot{}, err
	}
	access := s.effective(time.Now()).Access
	if access == "blocked" || (access == "read_only" && op != Read) {
		return Snapshot{}, ErrInactive
	}
	return s, nil
}
