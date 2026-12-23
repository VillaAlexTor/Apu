package device

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/location"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

type Locations struct {
	*Store
	vault      *location.Vault
	receiptKey []byte
}

func (store *Store) Locations(key []byte) (*Locations, error) {
	vault, err := location.NewVault(key)
	if err != nil {
		return nil, err
	}
	receipts, err := hkdf.Key(sha256.New, key, nil, "apu-location-batch-v1", 32)
	if err != nil {
		return nil, err
	}
	return &Locations{store, vault, receipts}, nil
}

const LocationVersion = "location-v1"

// CanWatch authorizes an invalidation channel without decrypting coordinates.
func (l *Locations) CanWatch(ctx context.Context, a family.Actor, familyID, id string) error {
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, a, familyID, nil); err != nil {
			return err
		}
		if err := subscription.Require(ctx, tx, a.TenantID, subscription.Read); err != nil {
			return err
		}
		var found bool
		err := tx.QueryRow(ctx, `SELECT true FROM devices d JOIN location_consents c ON d.id=c.device_id
		 WHERE d.tenant_id=$1 AND d.family_id=$2 AND d.id=$3 AND d.revoked_at IS NULL
		   AND c.version=$4 AND c.revoked_at IS NULL FOR SHARE`, a.TenantID, familyID, id, LocationVersion).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		return err
	})
}

// A request is not a grant. Only a signed response from the bound installation
// can grant access, and a new consent never exposes the previous history.
func (l *Locations) Request(ctx context.Context, actor family.Actor, familyID, id string) (string, error) {
	var consent string
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		days, err := subscription.HistoryDays(ctx, tx, actor.TenantID, subscription.Write)
		if err != nil {
			return err
		}
		var active bool
		err = tx.QueryRow(ctx, `SELECT true FROM devices WHERE tenant_id=$1 AND family_id=$2 AND id=$3 AND revoked_at IS NULL FOR UPDATE`, actor.TenantID, familyID, id).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO location_consents(device_id,requested_by,version,history_days)
    VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING RETURNING id::text`, id, actor.UserID, LocationVersion, days).Scan(&consent)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "location", "location.requested", id)
	})
	if err != nil {
		return "", err
	}
	return consent, nil
}

func signedLocation(ctx context.Context, tx pgx.Tx, id, consent, action string, proof Proof) (location.Scope, error) {
	var scope location.Scope
	if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(consent) {
		return scope, ErrProof
	}
	scope.DeviceID, scope.ConsentID = id, consent
	var key []byte
	err := tx.QueryRow(ctx, `SELECT tenant_id::text,family_id::text,public_key FROM devices
  WHERE id=$1 AND revoked_at IS NULL FOR UPDATE`, id).Scan(&scope.TenantID, &scope.FamilyID, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return scope, ErrProof
	}
	if err != nil {
		return scope, err
	}
	now := time.Now().UTC()
	if !proof.verified(key, id, LocationVersion+"\n"+consent+"\n"+action, now) {
		return scope, ErrProof
	}
	return scope, consumeNonce(ctx, tx, id, proof.Nonce, now)
}

// Decide permits withdrawal even after subscription expiry.
func (l *Store) Decide(ctx context.Context, id, consent string, grant bool, proof Proof) error {
	return l.decide(ctx, id, consent, grant, false, proof)
}

func (l *Store) GrantWithZones(ctx context.Context, id, consent string, proof Proof) error {
	return l.decide(ctx, id, consent, true, true, proof)
}

func (l *Store) decide(ctx context.Context, id, consent string, grant, zones bool, proof Proof) error {
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		action := "withdraw"
		if grant {
			action = "grant"
			if zones {
				action = "grant-zones"
			}
		}
		scope, err := signedLocation(ctx, tx, id, consent, action, proof)
		if err != nil {
			return err
		}
		query := `UPDATE location_consents SET revoked_at=clock_timestamp() WHERE device_id=$1 AND id=$2 AND version=$3 AND revoked_at IS NULL`
		args := []any{id, consent, LocationVersion}
		if grant {
			days, err := locationWriteAccess(ctx, tx, scope.TenantID)
			if err != nil {
				return err
			}
			args = append(args, zones, days)
			query = `UPDATE location_consents SET granted_at=clock_timestamp(),allow_geofences=$4,history_days=least(history_days,$5) WHERE device_id=$1 AND id=$2 AND version=$3 AND revoked_at IS NULL AND granted_at IS NULL`
		}
		result, err := tx.Exec(ctx, query, args...)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return location.ErrUnavailable
		}
		return audit(ctx, tx, family.Actor{TenantID: scope.TenantID}, "location", "location."+action, id)
	})
}

func (l *Locations) Ingest(ctx context.Context, id, consent, batchID string, body []byte, proof Proof) error {
	if len(body) > location.MaxBodyBytes || !uuidPattern.MatchString(batchID) {
		return location.ErrInvalid
	}
	digest := sha256.Sum256(body)
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		scope, err := signedLocation(ctx, tx, id, consent, "upload\n"+batchID+"\n"+hex.EncodeToString(digest[:]), proof)
		if err != nil {
			return err
		}
		days, err := locationWriteAccess(ctx, tx, scope.TenantID)
		if err != nil {
			return err
		}
		var grant, now time.Time
		var zones bool
		var approved int
		err = tx.QueryRow(ctx, `SELECT granted_at,clock_timestamp(),allow_geofences,history_days FROM location_consents
    WHERE device_id=$1 AND id=$2 AND version=$3 AND granted_at IS NOT NULL AND revoked_at IS NULL FOR SHARE`, id, consent, LocationVersion).Scan(&grant, &now, &zones, &approved)
		if errors.Is(err, pgx.ErrNoRows) {
			return location.ErrUnavailable
		}
		if err != nil {
			return err
		}
		mac := hmac.New(sha256.New, l.receiptKey)
		mac.Write([]byte(id + consent + batchID))
		mac.Write(digest[:])
		receipt := mac.Sum(nil)
		// The device lock serializes initial writes and retries, including
		// requests whose first success was never received by the phone.
		var prior []byte
		err = tx.QueryRow(ctx, `SELECT receipt FROM location_batches
		 WHERE device_id=$1 AND consent_id=$2 AND batch_id=$3 FOR UPDATE`, id, consent, batchID).Scan(&prior)
		if err == nil {
			if !hmac.Equal(prior, receipt) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		days = min(days, approved)
		samples, err := location.DecodeBatch(body, grant, now, days)
		if err != nil {
			return err
		}
		var fresh []location.Sample
		for _, s := range samples {
			r, err := l.vault.Seal(scope, s)
			if err != nil {
				return err
			}
			result, err := tx.Exec(ctx, `INSERT INTO location_samples(device_id,consent_id,event_id,captured_at,ciphertext)
      VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, consent, r.EventID, r.CapturedAt, r.Ciphertext)
			if err != nil {
				return err
			}
			if result.RowsAffected() == 0 {
				var prior location.Record
				err = tx.QueryRow(ctx, `SELECT event_id::text,captured_at,ciphertext FROM location_samples
      WHERE device_id=$1 AND consent_id=$2 AND event_id=$3`, id, consent, s.EventID).Scan(&prior.EventID, &prior.CapturedAt, &prior.Ciphertext)
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrConflict
				}
				if err != nil {
					return err
				}
				old, err := l.vault.Open(scope, prior)
				if err != nil {
					return err
				}
				if old != s {
					return ErrConflict
				}
			} else if zones {
				fresh = append(fresh, s)
			}
		}
		if len(fresh) > 0 {
			if err := l.evaluate(ctx, tx, scope, fresh, now.Add(-time.Duration(days)*24*time.Hour)); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO location_batches(device_id,consent_id,batch_id,receipt)
		 VALUES ($1,$2,$3,$4)`, id, consent, batchID, receipt); err != nil {
			return err
		}
		return audit(ctx, tx, family.Actor{TenantID: scope.TenantID}, "location", "location.ingested", id)
	})
}

type Cursor struct {
	CapturedAt time.Time `json:"captured_at"`
	EventID    string    `json:"event_id"`
}
type LatestFix struct {
	ReceivedAt time.Time `json:"receivedAt"`
	Stale      bool      `json:"stale"`
}

type History struct {
	Latest        *LatestFix        `json:"latest,omitempty"`
	RetainedAfter time.Time         `json:"retainedAfter"`
	Fences        []location.Fence  `json:"geofences,omitempty"`
	Events        []ZoneEvent       `json:"events,omitempty"`
	ConsentID     string            `json:"consentId"`
	Items         []location.Sample `json:"items"`
	Next          *Cursor           `json:"next_cursor,omitempty"`
}

func (l *Locations) History(ctx context.Context, actor family.Actor, familyID, id string, before *Cursor, limit int) (History, error) {
	return l.HistoryOnDay(ctx, actor, familyID, id, before, limit, "")
}

type captureRange struct{ start, end *time.Time }

// Match the calendar used by both panels, independently of the timezone of
// the browser, the API process and the database connection.
func calendarDay(day string) (captureRange, error) {
	if day == "" {
		return captureRange{}, nil
	}
	zone, err := time.LoadLocation("America/La_Paz")
	if err != nil {
		return captureRange{}, err
	}
	start, err := time.ParseInLocation(time.DateOnly, day, zone)
	if err != nil || start.Year() < 1 {
		return captureRange{}, location.ErrInvalid
	}
	end := start.AddDate(0, 0, 1)
	return captureRange{start: &start, end: &end}, nil
}

// HistoryOnDay returns newest first. Pairing, consent and assignment remain
// locked through audit. An empty day selects the whole authorized history.
func (l *Locations) HistoryOnDay(ctx context.Context, actor family.Actor, familyID, id string, before *Cursor, limit int, day string) (History, error) {
	if limit < 1 || limit > 100 || before != nil && (!uuidPattern.MatchString(before.EventID) || before.CapturedAt.IsZero()) {
		return History{}, location.ErrInvalid
	}
	period, err := calendarDay(day)
	if err != nil {
		return History{}, err
	}
	var page History
	err = pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := authorize(ctx, tx, actor, familyID, nil); err != nil {
			return err
		}
		days, err := subscription.HistoryDays(ctx, tx, actor.TenantID, subscription.Read)
		if err != nil {
			return err
		}
		scope := location.Scope{TenantID: actor.TenantID, FamilyID: familyID, DeviceID: id}
		var zones bool
		var approved int
		var now time.Time
		err = tx.QueryRow(ctx, `SELECT c.id::text,c.allow_geofences,c.history_days,clock_timestamp() FROM devices d JOIN location_consents c ON c.device_id=d.id
   WHERE d.tenant_id=$1 AND d.family_id=$2 AND d.id=$3 AND d.revoked_at IS NULL
    AND c.version=$4 AND c.granted_at IS NOT NULL AND c.revoked_at IS NULL FOR SHARE`, actor.TenantID, familyID, id, LocationVersion).Scan(&scope.ConsentID, &zones, &approved, &now)
		if errors.Is(err, pgx.ErrNoRows) {
			return family.ErrNotFound
		}
		if err != nil {
			return err
		}
		page.ConsentID = scope.ConsentID
		days = min(days, approved)
		page.RetainedAfter = now.UTC().Add(-time.Duration(days) * 24 * time.Hour)
		if zones && before == nil {
			if err := l.readZones(ctx, tx, scope, period, &page); err != nil {
				return err
			}
		}
		var at, event any
		if before != nil {
			at, event = before.CapturedAt, before.EventID
		}
		rows, err := tx.Query(ctx, `SELECT event_id::text,captured_at,ciphertext,received_at FROM location_samples
   WHERE device_id=$1 AND consent_id=$2 AND captured_at>$3
   AND ($4::timestamptz IS NULL OR (captured_at,event_id)<($4,$5::uuid))
   AND captured_at>=coalesce($7::timestamptz,'-infinity') AND captured_at<coalesce($8::timestamptz,'infinity')
   ORDER BY captured_at DESC,event_id DESC LIMIT $6`, id, scope.ConsentID, page.RetainedAfter, at, event, limit+1, period.start, period.end)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (location.Sample, error) {
			var r location.Record
			var received time.Time
			if err := row.Scan(&r.EventID, &r.CapturedAt, &r.Ciphertext, &received); err != nil {
				return location.Sample{}, err
			}
			if before == nil && page.Latest == nil {
				page.Latest = &LatestFix{ReceivedAt: received.UTC(), Stale: now.Sub(r.CapturedAt) >= 5*time.Minute}
			}
			return l.vault.Open(scope, r)
		})
		if err != nil {
			return err
		}
		if len(page.Items) > limit {
			page.Items = page.Items[:limit]
			last := page.Items[limit-1]
			page.Next = &Cursor{last.CapturedAt, last.EventID}
		}
		var newest, oldest any
		if len(page.Items) > 0 {
			newest = page.Items[0].CapturedAt
			oldest = page.Items[len(page.Items)-1].CapturedAt
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log(actor_user_id,tenant_id,resource_type,action,resource_id,metadata)
		 VALUES ($1,$2,'location','location.read',$3,jsonb_build_object('result','ok','count',$4::int,
		 'from',$5::timestamptz,'to',$6::timestamptz))`, actor.UserID, actor.TenantID, id, len(page.Items), oldest, newest)
		return err
	})
	if err != nil {
		return History{}, err
	}
	return page, nil
}
