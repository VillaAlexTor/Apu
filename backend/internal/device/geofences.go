package device

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/location"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

type ZoneEvent struct {
	ID      string    `json:"id"`
	FenceID string    `json:"geofenceId"`
	Kind    string    `json:"type"`
	At      time.Time `json:"occurredAt"`
}

type NewZone struct {
	ConsentID string `json:"consentId"`
	EventID   string `json:"eventId"`
	Name      string `json:"name"`
	Radius    int    `json:"radius"`
}

func zonePermission(ctx context.Context, tx pgx.Tx, a family.Actor, scope location.Scope, creating bool) (int, error) {
	if _, err := authorize(ctx, tx, a, scope.FamilyID, nil); err != nil {
		return 0, err
	}
	// Plan changes lock the subscription before the consent. Deletion is
	// available even when new writes are paused.
	if creating {
		if err := subscription.Require(ctx, tx, a.TenantID, subscription.AddGeofence); err != nil {
			return 0, err
		}
	}
	var days int
	err := tx.QueryRow(ctx, `SELECT c.history_days FROM devices d JOIN location_consents c ON c.device_id=d.id
  WHERE d.id=$1 AND d.tenant_id=$2 AND d.family_id=$3 AND d.revoked_at IS NULL
   AND c.id=$4 AND c.version=$5 AND c.granted_at IS NOT NULL AND c.revoked_at IS NULL AND c.allow_geofences
   FOR UPDATE OF d FOR SHARE OF c`, scope.DeviceID, scope.TenantID, scope.FamilyID, scope.ConsentID, LocationVersion).Scan(&days)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, family.ErrNotFound
	}
	return days, err
}

// CreateZone resolves the requested point on the server. A client cannot
// submit a position from a different authorization or outside retention.
func (l *Locations) CreateZone(ctx context.Context, a family.Actor, familyID, id string, input NewZone) (location.Fence, error) {
	if !uuidPattern.MatchString(input.ConsentID) || !uuidPattern.MatchString(input.EventID) {
		return location.Fence{}, location.ErrInvalid
	}
	scope := location.Scope{TenantID: a.TenantID, FamilyID: familyID, DeviceID: id, ConsentID: input.ConsentID}
	var f location.Fence
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		approved, err := zonePermission(ctx, tx, a, scope, true)
		if err != nil {
			return err
		}
		days, err := subscription.HistoryDays(ctx, tx, a.TenantID, subscription.Write)
		if err != nil {
			return err
		}
		var r location.Record
		err = tx.QueryRow(ctx, `SELECT event_id::text,captured_at,ciphertext,gen_random_uuid()::text FROM location_samples
   WHERE device_id=$1 AND consent_id=$2 AND event_id=$3 AND captured_at>statement_timestamp()-$4::int*interval '24 hours' FOR SHARE`,
			id, input.ConsentID, input.EventID, min(approved, days)).Scan(&r.EventID, &r.CapturedAt, &r.Ciphertext, &f.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		if err != nil {
			return err
		}
		ref, err := l.vault.Open(scope, r)
		if err != nil {
			return err
		}
		f.Name, f.Radius, f.Latitude, f.Longitude = input.Name, input.Radius, ref.Latitude, ref.Longitude
		ciphertext, err := l.vault.SealFence(scope, f)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO geofences(id,device_id,consent_id,ciphertext) VALUES($1,$2,$3,$4)`, f.ID, id, input.ConsentID, ciphertext)
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "location", "geofence.created", id)
	})
	if err != nil {
		return location.Fence{}, err
	}
	return f, nil
}

func (l *Locations) DeleteZone(ctx context.Context, a family.Actor, familyID, id, consent, zoneID string) error {
	if !uuidPattern.MatchString(consent) || !uuidPattern.MatchString(zoneID) {
		return location.ErrInvalid
	}
	scope := location.Scope{TenantID: a.TenantID, FamilyID: familyID, DeviceID: id, ConsentID: consent}
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := zonePermission(ctx, tx, a, scope, false); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM geofences WHERE device_id=$1 AND consent_id=$2 AND id=$3`, id, consent, zoneID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return family.ErrNotFound
		}
		return audit(ctx, tx, a, "location", "geofence.removed", id)
	})
}

type savedFence struct {
	location.Fence
	created time.Time
	last    *time.Time
	inside  *bool
}

func (l *Locations) fences(ctx context.Context, tx pgx.Tx, s location.Scope) ([]savedFence, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,ciphertext,created_at,last_at,inside FROM geofences
  WHERE device_id=$1 AND consent_id=$2 ORDER BY created_at,id`, s.DeviceID, s.ConsentID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (savedFence, error) {
		var f savedFence
		var ciphertext []byte
		if err := row.Scan(&f.ID, &ciphertext, &f.created, &f.last, &f.inside); err != nil {
			return savedFence{}, err
		}
		decode, err := l.vault.OpenFence(s, f.ID, ciphertext)
		f.Fence = decode
		return f, err
	})
}

// The device lock serializes evaluation and consent changes. Late arrivals
// remain in the history but cannot rewind the last confirmed state.
func (l *Locations) evaluate(ctx context.Context, tx pgx.Tx, s location.Scope, samples []location.Sample, cutoff time.Time) error {
	fences, err := l.fences(ctx, tx, s)
	if err != nil {
		return err
	}
	sort.Slice(samples, func(i, j int) bool {
		if samples[i].CapturedAt.Equal(samples[j].CapturedAt) {
			return samples[i].EventID < samples[j].EventID
		}
		return samples[i].CapturedAt.Before(samples[j].CapturedAt)
	})
	for _, f := range fences {
		updated := false
		for _, sample := range samples {
			if sample.CapturedAt.Before(f.created) || f.last != nil && !sample.CapturedAt.After(*f.last) {
				continue
			}
			inside, known := f.Classify(sample)
			if !known {
				continue
			}
			if f.last != nil && f.last.After(cutoff) && f.inside != nil && inside != *f.inside {
				_, err = tx.Exec(ctx, `INSERT INTO geofence_events(fence_id,device_id,consent_id,event_id,entered)
    VALUES ($1,$2,$3,$4,$5) ON CONFLICT(fence_id,event_id) DO NOTHING`, f.ID, s.DeviceID, s.ConsentID, sample.EventID, inside)
				if err != nil {
					return err
				}
			}
			f.last, f.inside = &sample.CapturedAt, &inside
			updated = true
		}
		if updated {
			_, err := tx.Exec(ctx, `UPDATE geofences SET last_at=$2,inside=$3 WHERE id=$1`, f.ID, f.last, f.inside)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *Locations) readZones(ctx context.Context, tx pgx.Tx, s location.Scope, period captureRange, page *History) error {
	fences, err := l.fences(ctx, tx, s)
	if err != nil {
		return err
	}
	for _, f := range fences {
		page.Fences = append(page.Fences, f.Fence)
	}
	if len(fences) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT e.id::text,e.fence_id::text,e.entered,l.captured_at FROM geofence_events e JOIN location_samples l
   ON (l.device_id,l.consent_id,l.event_id)=(e.device_id,e.consent_id,e.event_id)
   WHERE e.device_id=$1 AND e.consent_id=$2 AND l.captured_at>$3
   AND l.captured_at>=coalesce($4::timestamptz,'-infinity') AND l.captured_at<coalesce($5::timestamptz,'infinity')
   ORDER BY l.captured_at DESC,e.id DESC LIMIT 25`, s.DeviceID, s.ConsentID, page.RetainedAfter, period.start, period.end)
	if err != nil {
		return err
	}
	page.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ZoneEvent, error) {
		var event ZoneEvent
		var entered bool
		if err := row.Scan(&event.ID, &event.FenceID, &entered, &event.At); err != nil {
			return ZoneEvent{}, err
		}
		event.At = event.At.UTC()
		event.Kind = "geofence.exited"
		if entered {
			event.Kind = "geofence.entered"
		}
		return event, nil
	})
	return err
}
