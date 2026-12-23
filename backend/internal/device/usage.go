package device

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
)

const UsageVersion = "usage-v1"
const MaxUsageBody = 8192

var ErrUsage = errors.New("invalid usage report")

type UsageStatus struct {
	Revision   int64 `json:"revision,omitempty"`
	Available  bool  `json:"available"`
	HasReports bool  `json:"hasReports,omitempty"`
}
type AppMinutes struct {
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
}

type DeviceSnapshot struct {
	ObservedAt     time.Time `json:"observedAt"`
	BatteryPercent int       `json:"batteryPercent"`
	Charging       bool      `json:"charging"`
	Internet       string    `json:"internet"`
}

type UsageReport struct {
	Day      string          `json:"day"`
	Minutes  int             `json:"minutes"`
	Partial  bool            `json:"partial"`
	Apps     []AppMinutes    `json:"apps"`
	Snapshot *DeviceSnapshot `json:"snapshot,omitempty"`
}
type UsageDay struct {
	UsageReport
	SharedAt time.Time `json:"sharedAt"`
}
type UsageHistory struct {
	Today string     `json:"today"`
	Days  []UsageDay `json:"days"`
}

type Reports struct {
	*Store
	vault cipher.AEAD
}

func (store *Store) Reports(master []byte) (*Reports, error) {
	if len(master) != 32 || bytes.Equal(master, make([]byte, 32)) {
		return nil, ErrUsage
	}
	key, err := hkdf.Key(sha256.New, master, nil, "apu-usage-reports-v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	vault, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Reports{store, vault}, nil
}

// The wire schema deliberately excludes package IDs, event times and activity
// details. Validation is strict even for signed devices. Decode object keys
// explicitly to disallow repeated, case-variant or omitted fields.
func fields(d *json.Decoder, required []string, read func(string) bool) bool {
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(required))
	for d.More() {
		tok, err := d.Token()
		name, ok := tok.(string)
		if err != nil || !ok || seen[name] || !read(name) {
			return false
		}
		seen[name] = true
	}
	for _, name := range required {
		if !seen[name] {
			return false
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

func readApps(d *json.Decoder) ([]AppMinutes, bool) {
	if start, err := d.Token(); err != nil || start != json.Delim('[') {
		return nil, false
	}
	apps := []AppMinutes{}
	for d.More() {
		var app AppMinutes
		ok := fields(d, []string{"name", "minutes"}, func(k string) bool {
			switch k {
			case "name":
				return d.Decode(&app.Name) == nil
			case "minutes":
				return d.Decode(&app.Minutes) == nil
			default:
				return false
			}
		})
		if !ok || len(apps) == 5 || app.Minutes <= 0 || app.Name == "" || utf8.RuneCountInString(app.Name) > 60 || strings.TrimSpace(app.Name) != app.Name {
			return nil, false
		}
		for _, c := range app.Name {
			if !unicode.IsPrint(c) || c == utf8.RuneError {
				return nil, false
			}
		}
		for _, prev := range apps {
			if strings.EqualFold(prev.Name, app.Name) || prev.Minutes < app.Minutes {
				return nil, false
			}
		}
		apps = append(apps, app)
	}
	end, err := d.Token()
	return apps, err == nil && end == json.Delim(']')
}

// A single coarse snapshot, never network names, addresses or a stream of changes.
func readSnapshot(d *json.Decoder) (*DeviceSnapshot, bool) {
	var s DeviceSnapshot
	ok := fields(d, []string{"observedAt", "batteryPercent", "charging", "internet"}, func(k string) bool {
		switch k {
		case "observedAt":
			var observed string
			if d.Decode(&observed) != nil {
				return false
			}
			t, err := time.Parse(time.RFC3339, observed)
			if err != nil || observed != t.UTC().Truncate(time.Minute).Format(time.RFC3339) {
				return false
			}
			s.ObservedAt = t
			return true
		case "batteryPercent":
			var pct *int
			if d.Decode(&pct) != nil || pct == nil || *pct < 0 || *pct > 100 {
				return false
			}
			s.BatteryPercent = *pct
			return true
		case "charging":
			var charging *bool
			if d.Decode(&charging) != nil || charging == nil {
				return false
			}
			s.Charging = *charging
			return true
		case "internet":
			return d.Decode(&s.Internet) == nil && (s.Internet == "validated" || s.Internet == "unverified" || s.Internet == "offline")
		default:
			return false
		}
	})
	return &s, ok
}

func decodeReport(raw []byte) (UsageReport, error) {
	if len(raw) > MaxUsageBody || !utf8.Valid(raw) {
		return UsageReport{}, ErrUsage
	}
	var report UsageReport
	d := json.NewDecoder(bytes.NewReader(raw))
	valid := fields(d, []string{"day", "minutes", "partial", "apps"}, func(key string) bool {
		switch key {
		case "day":
			return d.Decode(&report.Day) == nil
		case "minutes":
			var n *int
			if d.Decode(&n) != nil || n == nil {
				return false
			}
			report.Minutes = *n
			return true
		case "partial":
			var flag *bool
			if d.Decode(&flag) != nil || flag == nil {
				return false
			}
			report.Partial = *flag
			return true
		case "apps":
			var ok bool
			report.Apps, ok = readApps(d)
			return ok
		case "snapshot":
			var ok bool
			report.Snapshot, ok = readSnapshot(d)
			return ok
		default:
			return false
		}
	})
	if _, err := d.Token(); !valid || err != io.EOF || report.Minutes < 0 || report.Minutes > 1440 {
		return UsageReport{}, ErrUsage
	}
	if _, err := time.Parse(time.DateOnly, report.Day); err != nil {
		return UsageReport{}, ErrUsage
	}
	for _, app := range report.Apps {
		if app.Minutes > report.Minutes {
			return UsageReport{}, ErrUsage
		}
	}
	return report, nil
}

func requireReportsAccess(ctx context.Context, tx pgx.Tx, a family.Actor, familyID, id string) (string, error) {
	if _, err := authorize(ctx, tx, a, familyID, nil); err != nil {
		return "", err
	}
	if err := subscription.Require(ctx, tx, a.TenantID, subscription.Read); err != nil {
		return "", err
	}
	var today string
	err := tx.QueryRow(ctx, `SELECT to_char(clock_timestamp() AT TIME ZONE 'America/La_Paz','YYYY-MM-DD')
		FROM devices WHERE id=$1 AND tenant_id=$2 AND family_id=$3 AND revoked_at IS NULL FOR SHARE`, id, a.TenantID, familyID).Scan(&today)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", family.ErrNotFound
	}
	return today, err
}

func (r *Reports) CanWatch(ctx context.Context, a family.Actor, familyID, id string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := requireReportsAccess(ctx, tx, a, familyID, id)
		return err
	})
}

func (r *Reports) History(ctx context.Context, a family.Actor, familyID, id string) (UsageHistory, error) {
	var page UsageHistory
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		page.Today, err = requireReportsAccess(ctx, tx, a, familyID, id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT report_id::text,to_char(day,'YYYY-MM-DD'),shared_at,ciphertext
    FROM usage_reports WHERE device_id=$1 AND day BETWEEN $2::text::date-6 AND $2::text::date ORDER BY day DESC LIMIT 7`, id, page.Today)
		if err != nil {
			return err
		}
		page.Days, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (UsageDay, error) {
			var rid, day string
			var at time.Time
			var sealed []byte
			if err := row.Scan(&rid, &day, &at, &sealed); err != nil {
				return UsageDay{}, err
			}
			raw, err := r.vault.Open(nil, nil, sealed, usageAAD(a.TenantID, familyID, id, rid, day))
			if err != nil {
				return UsageDay{}, err
			}
			item, err := decodeReport(raw)
			if err != nil || item.Day != day {
				return UsageDay{}, errors.New("invalid stored usage report")
			}
			return UsageDay{item, at.UTC()}, nil
		})
		if err != nil {
			return err
		}
		return audit(ctx, tx, a, "usage", "usage.read", id)
	})
	if err != nil {
		return UsageHistory{}, err
	}
	return page, nil
}

func usageAAD(tenant, familyID, id, report, day string) []byte {
	return []byte(strings.Join([]string{UsageVersion, tenant, familyID, id, report, day}, "\n"))
}

func (s *Store) EraseReports(ctx context.Context, id string, revision int64, proof Proof) error {
	return s.reportOperation(ctx, id, revision, fmt.Sprintf("erase\n%d", revision), proof,
		func(tx pgx.Tx, actor family.Actor, _ string, current int64) error {
			if current != revision {
				return ErrConflict
			}
			if _, err := tx.Exec(ctx, "DELETE FROM usage_reports WHERE device_id=$1", id); err != nil {
				return err
			}
			return recordChange(ctx, tx, actor, "usage.erased", id)
		})
}

func recordChange(ctx context.Context, tx pgx.Tx, actor family.Actor, action, id string) error {
	if _, err := tx.Exec(ctx, "UPDATE devices SET usage_revision=usage_revision+1 WHERE id=$1", id); err != nil {
		return err
	}
	return audit(ctx, tx, actor, "usage", action, id)
}

// Serialize each disclosure with disconnection, replacement and withdrawal.
func (s *Store) reportOperation(ctx context.Context, id string, revision int64, action string, proof Proof, fn func(pgx.Tx, family.Actor, string, int64) error) error {
	if revision <= 0 {
		return ErrUsage
	}
	return s.signedUsage(ctx, id, action, proof, fn)
}

func (s *Store) signedUsage(ctx context.Context, id, action string, proof Proof, fn func(pgx.Tx, family.Actor, string, int64) error) error {
	if !uuidPattern.MatchString(id) {
		return ErrUsage
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var actor family.Actor
		var familyID string
		var key []byte
		var current int64
		err := tx.QueryRow(ctx, `SELECT tenant_id::text,family_id::text,public_key,usage_revision FROM devices
   WHERE id=$1 AND revoked_at IS NULL FOR UPDATE`, id).Scan(&actor.TenantID, &familyID, &key, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProof
		}
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if !proof.verified(key, id, UsageVersion+"\n"+action, now) {
			return ErrProof
		}
		if err = consumeNonce(ctx, tx, id, proof.Nonce, now); err != nil {
			return err
		}
		return fn(tx, actor, familyID, current)
	})
}

func (r *Reports) Share(ctx context.Context, id, rid string, revision int64, raw []byte, proof Proof) error {
	if len(raw) > MaxUsageBody || !uuidPattern.MatchString(rid) {
		return ErrUsage
	}
	digest := sha256.Sum256(raw)
	action := fmt.Sprintf("share\n%d\n%s\n%x", revision, rid, digest)
	return r.reportOperation(ctx, id, revision, action, proof, func(tx pgx.Tx, a family.Actor, familyID string, current int64) error {
		if _, err := locationWriteAccess(ctx, tx, a.TenantID); err != nil {
			return err
		}
		report, err := decodeReport(raw)
		if err != nil {
			return err
		}
		aad := usageAAD(a.TenantID, familyID, id, rid, report.Day)
		var old []byte
		err = tx.QueryRow(ctx, "SELECT ciphertext FROM usage_reports WHERE device_id=$1 AND report_id=$2", id, rid).Scan(&old)
		if err == nil {
			previous, err := r.vault.Open(nil, nil, old, aad)
			if err != nil || !bytes.Equal(previous, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if current != revision {
			return ErrConflict
		}
		var snapshot *time.Time
		if report.Snapshot != nil {
			snapshot = &report.Snapshot.ObservedAt
		}
		var valid bool
		err = tx.QueryRow(ctx, `WITH clock AS (SELECT clock_timestamp() AS ts),
		input AS (SELECT ts, ts AT TIME ZONE 'America/La_Paz' AS local_now,
			$1::text::date AS day, $3::timestamptz AS observed FROM clock)
		SELECT day BETWEEN local_now::date-1 AND local_now::date
			AND $2::int <= extract(epoch from (local_now-day))/60
			AND (observed IS NULL OR (
				(observed AT TIME ZONE 'America/La_Paz')::date=day
				AND observed BETWEEN ts-interval '15 minutes' AND ts+interval '5 minutes'
			)) FROM input`, report.Day, report.Minutes, snapshot).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return ErrUsage
		}
		if r.vault.NonceSize() != 0 {
			return errors.New("unexpected usage cipher mode")
		}
		sealed := r.vault.Seal(nil, nil, raw, aad) // #nosec G407 -- NewGCMWithRandomNonce generates a fresh nonce per call.
		_, err = tx.Exec(ctx, `INSERT INTO usage_reports(device_id,report_id,day,ciphertext,consent_version) VALUES ($1,$2,$3,$4,$5)
    ON CONFLICT(device_id,day) DO UPDATE SET report_id=EXCLUDED.report_id,shared_at=clock_timestamp(),
    ciphertext=EXCLUDED.ciphertext,consent_version=EXCLUDED.consent_version`, id, rid, report.Day, sealed, UsageVersion)
		if err != nil {
			return err
		}
		return recordChange(ctx, tx, a, "usage.shared", id)
	})
}
