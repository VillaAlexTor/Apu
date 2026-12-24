// Package attempts keeps fixed-window admission counters shared by every API
// instance connected to the same PostgreSQL writer.
package attempts

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
	key  []byte
}

// New derives a purpose-specific key from an existing cluster-wide secret.
// Neither email addresses nor network addresses are sent to PostgreSQL.
func New(pool *pgxpool.Pool, secret []byte) (*Store, error) {
	if pool == nil || len(secret) != 32 {
		return nil, errors.New("invalid attempt store configuration")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, "apu/attempt-windows/v1", 32)
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool, key: key}, nil
}

func (s *Store) bucket(scope, subject string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(scope))
	mac.Write([]byte{0})
	mac.Write([]byte(subject))
	return mac.Sum(nil)
}

// Allow never reads the count outside the atomic write. Concurrent requests
// serialize on the unique bucket. A denial does not extend the window.
func (s *Store) Allow(ctx context.Context, scope, subject string, limit int, window time.Duration) (bool, error) {
	if limit < 1 || window < time.Second || window%time.Second != 0 || scope == "" || subject == "" {
		return false, errors.New("invalid attempt policy")
	}
	tag, err := s.write(ctx, `
		INSERT INTO attempt_windows AS w (bucket, attempts, expires_at)
		VALUES ($1, 1, statement_timestamp() + make_interval(secs => $2))
		ON CONFLICT (bucket) DO UPDATE SET
		  attempts = CASE WHEN w.expires_at <= statement_timestamp() THEN 1 ELSE w.attempts + 1 END,
		  expires_at = CASE WHEN w.expires_at <= statement_timestamp() THEN EXCLUDED.expires_at ELSE w.expires_at END
		WHERE w.expires_at <= statement_timestamp() OR w.attempts < $3`,
		s.bucket(scope, subject), window.Seconds(), limit)
	return err == nil && tag.RowsAffected() == 1, err
}

// Reset clears all related counters in a single statement after success.
func (s *Store) Reset(ctx context.Context, scope string, subjects ...string) error {
	buckets := make([][]byte, len(subjects))
	for i, subject := range subjects {
		buckets[i] = s.bucket(scope, subject)
	}
	_, err := s.write(ctx, "DELETE FROM attempt_windows WHERE bucket = ANY($1::bytea[])", buckets)
	return err
}

// Bound lock waits in PostgreSQL too. A connection lost while waiting on a
// busy row must not later commit a queued increment or reset on its own.
func (s *Store) write(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var tag pgconn.CommandTag
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue("SET LOCAL lock_timeout = '1s'")
		batch.Queue(query, args...).Exec(func(result pgconn.CommandTag) error {
			tag = result
			return ctx.Err()
		})
		return tx.SendBatch(ctx, batch).Close()
	})
	return tag, err
}

// Ready checks the schema and privileges without changing a user's budget.
func (s *Store) Ready(ctx context.Context) error {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT
		NOT pg_is_in_recovery() AND NOT current_setting('transaction_read_only')::boolean AND
		has_table_privilege('attempt_windows','SELECT') AND
		has_table_privilege('attempt_windows','INSERT') AND
		has_table_privilege('attempt_windows','UPDATE') AND
		has_table_privilege('attempt_windows','DELETE')`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("attempt store is not writable")
	}
	return nil
}
