package realtime

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Bus struct {
	pool      *pgxpool.Pool
	aead      cipher.AEAD
	source    string
	log       *slog.Logger
	apply     func(Event)
	resync    func()
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	connected atomic.Bool
	seen      map[string]struct{}
	recent    [4096]string
	next      int
}

// Start registers LISTEN before accepting viewers. Each process uses one
// dedicated session outside the HTTP pool so a small pool cannot deadlock.
func Start(parent context.Context, pool *pgxpool.Pool, secret []byte, log *slog.Logger, apply func(Event), resync func()) (*Bus, error) {
	if pool == nil || log == nil || apply == nil || resync == nil {
		return nil, errors.New("incomplete notification configuration")
	}
	aead, err := newCipher(secret)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	b := &Bus{pool: pool, aead: aead, source: rand.Text(), log: log, apply: apply, resync: resync,
		ctx: ctx, cancel: cancel, done: make(chan struct{}), seen: make(map[string]struct{})}
	conn, err := b.connect()
	if err != nil {
		b.log.Warn("realtime listener unavailable, retrying")
	} else {
		b.connected.Store(true)
	}
	go b.run(conn)
	return b, nil
}

func (b *Bus) Close()                { b.cancel(); <-b.done }
func (b *Bus) Done() <-chan struct{} { return b.ctx.Done() }
func (b *Bus) Connected() bool       { return b.connected.Load() && b.ctx.Err() == nil }

// Publish only follows a committed change. It cannot roll back the operation
// or be canceled by a disconnected caller. REST remains authoritative.
func (b *Bus) Publish(e Event) {
	data, err := b.seal(e, time.Now())
	if err == nil {
		ctx, cancel := context.WithTimeout(b.ctx, time.Second)
		defer cancel()
		_, err = b.pool.Exec(ctx, "SELECT pg_notify('"+channel+"', $1)", data)
	}
	if err != nil && b.ctx.Err() == nil {
		b.log.Warn("realtime notification not delivered")
	}
}

func (b *Bus) connect() (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(b.ctx, 5*time.Second)
	defer cancel()
	cfg := b.pool.Config().ConnConfig
	cfg.OnNotification = nil
	cfg.RuntimeParams["application_name"] = "apu-realtime"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if _, err = conn.Exec(ctx, "LISTEN "+channel); err != nil {
		closeSession(conn)
		return nil, err
	}
	return conn, nil
}

func closeSession(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

func (b *Bus) run(conn *pgx.Conn) {
	defer close(b.done)
	defer b.connected.Store(false)
	delay := time.Second
	for {
		if conn != nil {
			start := time.Now()
			b.receive(conn)
			b.connected.Store(false)
			closeSession(conn)
			if b.ctx.Err() != nil {
				return
			}
			if time.Since(start) > 30*time.Second {
				delay = time.Second
			}
			b.log.Warn("realtime listener disconnected, retrying")
		}
		select {
		case <-b.ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
		var err error
		conn, err = b.connect()
		if err != nil {
			continue
		}
		// LISTEN has committed. Revalidate current viewers and request a
		// fresh snapshot to cover anything missed during the interruption.
		b.resync()
		b.connected.Store(true)
		b.log.Info("realtime listener connected")
	}
}

func (b *Bus) receive(conn *pgx.Conn) {
	for b.ctx.Err() == nil {
		ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
		n, err := conn.WaitForNotification(ctx)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && b.ctx.Err() == nil {
			probe, stop := context.WithTimeout(b.ctx, 3*time.Second)
			err = conn.Ping(probe)
			stop()
			if err == nil {
				continue
			}
		}
		if err != nil {
			return
		}
		if n != nil && n.Channel == channel {
			if e, ok := b.open(n.Payload, time.Now()); ok {
				b.apply(e)
			}
		}
	}
}
