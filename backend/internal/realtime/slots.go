package realtime

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxPerUser = 6
const ttl = "clock_timestamp() + interval '75 seconds'"

var ErrFull = errors.New("concurrent connection limit reached")

// A fresh lease identifier fences off delayed renewals and releases from
// a previous owner, including one returning after a process suspension.
type Lease struct {
	pool     *pgxpool.Pool
	user, id string
	slot     int
}

// Acquire uses a fixed set of unique keys, never a separate count + insert.
func (b *Bus) Acquire(ctx context.Context, user string) (*Lease, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	l := &Lease{pool: b.pool, user: user}
	for slot := 1; slot <= MaxPerUser; slot++ {
		err := b.pool.QueryRow(ctx, `INSERT INTO websocket_slots AS w(user_id,slot,expires_at)
            VALUES ($1,$2,`+ttl+`)
            ON CONFLICT (user_id,slot) DO UPDATE
            SET lease_id=excluded.lease_id,expires_at=`+ttl+`
            WHERE w.expires_at <= clock_timestamp()
            RETURNING lease_id::text`, user, slot).Scan(&l.id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		l.slot = slot
		return l, nil
	}
	return nil, ErrFull
}

// Check before each delivery. Renew only at heartbeat time, never on behalf
// of a lease that has already expired or moved to another process.
func (l *Lease) Check(ctx context.Context, renew bool) error {
	const where = ` WHERE user_id=$1 AND slot=$2 AND lease_id=$3 AND expires_at > clock_timestamp()`
	sql := "SELECT 1 FROM websocket_slots" + where
	if renew {
		sql = "UPDATE websocket_slots SET expires_at=" + ttl + where + " RETURNING 1"
	}
	var ok int
	return l.pool.QueryRow(ctx, sql, l.user, l.slot, l.id).Scan(&ok)
}

func (l *Lease) Release() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := l.pool.Exec(ctx, "DELETE FROM websocket_slots WHERE user_id=$1 AND slot=$2 AND lease_id=$3", l.user, l.slot, l.id)
	return err
}

func ExpireSlots(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `DELETE FROM websocket_slots WHERE (user_id,slot) IN (
        SELECT user_id,slot FROM websocket_slots WHERE expires_at <= now()
        ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)`)
	return err
}
