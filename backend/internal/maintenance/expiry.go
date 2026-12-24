// Package maintenance removes expired credentials and locations in bounded batches.
package maintenance

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxBatch = 1000

// Leave a safety margin between authentication expiry and physical removal.
// Every statement in the transaction uses the same database clock cutoff.
const expired = " WHERE expires_at < now() - interval '1 hour' ORDER BY expires_at LIMIT $1"
const locked = " FOR UPDATE SKIP LOCKED"

const expiredUsage = " WHERE day < (now() AT TIME ZONE 'America/La_Paz')::date - 6 ORDER BY day LIMIT $1"
const dueNow = " WHERE expires_at <= now() ORDER BY expires_at LIMIT $1"
const removeAttempts = "DELETE FROM attempt_windows WHERE bucket IN (SELECT bucket FROM attempt_windows" + dueNow + locked + ")"

// ExpireAttempts bounds the lifetime of transient counters even when the
// operator hasn't enabled the separate retention job for user data.
func ExpireAttempts(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx, removeAttempts, MaxBatch)
	return tag.RowsAffected(), err
}

const expiredLocations = `SELECT l.device_id,l.event_id FROM location_samples l
 JOIN devices d ON d.id=l.device_id
 JOIN location_consents c ON c.id=l.consent_id
 JOIN subscriptions s ON s.tenant_id=d.tenant_id
 WHERE l.captured_at <= now() - least(c.history_days,($2::jsonb ->> s.plan_code)::int) * interval '24 hours'
 ORDER BY l.captured_at LIMIT $1`

type category struct {
	name, preview, remove string
}

// The identifiers are part of the queries, never command-line arguments.
var categories = []category{
	{"attempt_windows", "SELECT count(*) FROM (SELECT 1 FROM attempt_windows" + dueNow + ") AS candidates",
		removeAttempts},
	{"limit_proposals", "SELECT count(*) FROM (SELECT 1 FROM limit_proposals" + dueNow + ") AS candidates",
		"DELETE FROM limit_proposals WHERE device_id IN (SELECT device_id FROM limit_proposals" + dueNow + locked + ")"},
	{"usage_reports", "SELECT count(*) FROM (SELECT 1 FROM usage_reports" + expiredUsage + ") AS candidates",
		"DELETE FROM usage_reports WHERE (device_id,day) IN (SELECT device_id,day FROM usage_reports" + expiredUsage + locked + ")"},
	{"location_batches", "SELECT count(*) FROM (SELECT 1 FROM location_batches" + expired + ") AS candidates",
		"DELETE FROM location_batches WHERE (device_id,consent_id,batch_id) IN (SELECT device_id,consent_id,batch_id FROM location_batches" + expired + locked + ")"},
	{"sessions", "SELECT count(*) FROM (SELECT 1 FROM sessions" + expired + ") AS candidates",
		"DELETE FROM sessions WHERE id IN (SELECT id FROM sessions" + expired + locked + ")"},
	{"auth_challenges", "SELECT count(*) FROM (SELECT 1 FROM auth_challenges" + expired + ") AS candidates",
		"DELETE FROM auth_challenges WHERE id IN (SELECT id FROM auth_challenges" + expired + locked + ")"},
	{"password_reset_tokens", "SELECT count(*) FROM (SELECT 1 FROM password_reset_tokens" + expired + ") AS candidates",
		"DELETE FROM password_reset_tokens WHERE id IN (SELECT id FROM password_reset_tokens" + expired + locked + ")"},
	{"pairing_codes", "SELECT count(*) FROM (SELECT 1 FROM pairing_codes" + expired + ") AS candidates",
		"DELETE FROM pairing_codes WHERE id IN (SELECT id FROM pairing_codes" + expired + locked + ")"},
	{"device_nonces", "SELECT count(*) FROM (SELECT 1 FROM device_nonces" + expired + ") AS candidates",
		"DELETE FROM device_nonces WHERE (device_id,nonce) IN (SELECT device_id,nonce FROM device_nonces" + expired + locked + ")"},
}

// Expire processes at most limit rows per category in one transaction. The
// preview is read-only and cannot predict which rows will still be locked.
func Expire(ctx context.Context, pool *pgxpool.Pool, limit int, apply bool) (map[string]int64, error) {
	if limit < 1 || limit > MaxBatch {
		return nil, errors.New("invalid batch size")
	}
	options := pgx.TxOptions{}
	if !apply {
		options.AccessMode = pgx.ReadOnly
	}
	counts := make(map[string]int64, len(categories))
	err := pgx.BeginTxFunc(ctx, pool, options, func(tx pgx.Tx) error {
		var total int64
		for _, c := range categories {
			if !apply {
				var count int64
				if err := tx.QueryRow(ctx, c.preview, limit).Scan(&count); err != nil {
					return err
				}
				counts[c.name] = count
				continue
			}
			tag, err := tx.Exec(ctx, c.remove, limit)
			if err != nil {
				return err
			}
			counts[c.name] = tag.RowsAffected()
			total += tag.RowsAffected()
		}
		limits := subscription.HistoryLimits()
		var removed int64
		if apply {
			tag, err := tx.Exec(ctx, "DELETE FROM location_samples WHERE (device_id,event_id) IN ("+
				expiredLocations+" FOR UPDATE OF l SKIP LOCKED FOR SHARE OF s SKIP LOCKED)", limit, limits)
			if err != nil {
				return err
			}
			removed = tag.RowsAffected()
		} else if err := tx.QueryRow(ctx, "SELECT count(*) FROM ("+expiredLocations+") AS candidates", limit, limits).Scan(&removed); err != nil {
			return err
		}
		counts["location_samples"] = removed
		if total+removed == 0 || !apply {
			return nil
		}
		meta, err := json.Marshal(counts)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO audit_log (action,resource_type,metadata) VALUES ('maintenance.expired_removed','maintenance',$1)", string(meta))
		return err
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}
