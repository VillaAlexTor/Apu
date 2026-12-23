package device

import (
	"context"
	"errors"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

type LocationStatus struct {
	Geofences   bool       `json:"geofences"`
	ID          string     `json:"id,omitempty"`
	Version     string     `json:"version"`
	State       string     `json:"state"`
	HistoryDays int        `json:"historyDays,omitempty"`
	GrantedAt   *time.Time `json:"grantedAt,omitempty"`
}

func appendLocationStates(ctx context.Context, tx pgx.Tx, items []Device) error {
	ids := make([]string, len(items))
	index := make(map[string]*Device, len(items))
	for i := range items {
		d := &items[i]
		ids[i], index[d.ID] = d.ID, d
		d.Location = &LocationStatus{State: "off", Version: LocationVersion}
	}
	rows, err := tx.Query(ctx, `SELECT device_id::text,id::text,granted_at,allow_geofences FROM location_consents
  WHERE device_id=ANY($1::uuid[]) AND version=$2 AND revoked_at IS NULL`, ids, LocationVersion)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var deviceID string
		s := &LocationStatus{Version: LocationVersion, State: "pending"}
		if err := rows.Scan(&deviceID, &s.ID, &s.GrantedAt, &s.Geofences); err != nil {
			return err
		}
		d := index[deviceID]
		if s.GrantedAt != nil {
			t := s.GrantedAt.UTC()
			s.GrantedAt = &t
			s.State = "active"
			d.Modules = []string{"location"}
		}
		d.Location = s
	}
	return rows.Err()
}

func locationStatus(ctx context.Context, tx pgx.Tx, tenant, id string) (*LocationStatus, error) {
	s := &LocationStatus{Version: LocationVersion, State: "off"}
	var approved int
	err := tx.QueryRow(ctx, `SELECT id::text,granted_at,allow_geofences,coalesce(history_days,0) FROM location_consents WHERE device_id=$1 AND version=$2 AND revoked_at IS NULL`, id, LocationVersion).Scan(&s.ID, &s.GrantedAt, &s.Geofences, &approved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if s.ID != "" {
		s.State = "pending"
		if s.GrantedAt != nil {
			t := s.GrantedAt.UTC()
			s.GrantedAt = &t
			s.State = "active"
		}
	}
	// Even when writes are blocked the phone must know which grant to withdraw.
	days, err := locationWriteAccess(ctx, tx, tenant)
	if errors.Is(err, subscription.ErrInactive) {
		s.State = "paused"
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	s.HistoryDays = days
	if approved > 0 {
		s.HistoryDays = min(days, approved)
	}
	return s, nil
}

func locationWriteAccess(ctx context.Context, tx pgx.Tx, tenant string) (int, error) {
	var active bool
	if err := tx.QueryRow(ctx, "SELECT status='active' FROM tenants WHERE id=$1 FOR SHARE", tenant).Scan(&active); err != nil {
		return 0, err
	}
	if !active {
		return 0, subscription.ErrInactive
	}
	return subscription.HistoryDays(ctx, tx, tenant, subscription.Write)
}

// Stop may be used by a panel member without access to the phone's signing
// key. A stale page cannot cancel a subsequent grant for the same device.
func (store *Store) Stop(ctx context.Context, actor family.Actor, familyID, id, consent string) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		var active bool
		err := tx.QueryRow(ctx, `SELECT true FROM devices WHERE tenant_id=$1 AND family_id=$2 AND id=$3 AND revoked_at IS NULL FOR UPDATE`, actor.TenantID, familyID, id).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE location_consents SET revoked_at=clock_timestamp() WHERE id=$1 AND device_id=$2 AND revoked_at IS NULL`, consent, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return family.ErrNotFound
		}
		return audit(ctx, tx, actor, "location", "location.stopped", id)
	})
}
