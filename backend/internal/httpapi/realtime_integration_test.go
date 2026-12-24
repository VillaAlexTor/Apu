package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

func viewerInstance(t *testing.T, pool *pgxpool.Pool) (*Server, *httptest.Server) {
	t.Helper()
	store := device.NewStore(pool)
	locations, err := store.Locations(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	reports, err := store.Reports(bytes.Repeat([]byte{4}, 32))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(identity.NewStore(pool), family.NewStore(pool), subscription.NewStore(pool, time.Hour, false), store,
		slog.New(slog.NewTextHandler(io.Discard, nil)), Config{Attempts: testAttempts(t, pool), Locations: locations, Reports: reports, AllowedOrigin: "http://localhost:3001"})
	if err != nil {
		t.Fatal(err)
	}
	startTestEvents(t, s, pool)
	return s, httptest.NewServer(s.Handler(http.NotFound, http.NotFound))
}

const streamDevice = "33221100-0000-4000-8000-000000000001"

func streamDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := familyTestDatabase(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Norte','norte')`, testTenantA)
	exec(`INSERT INTO subscriptions(tenant_id) VALUES ($1)`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name) VALUES ($1,'viewer@example.invalid','Test')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'guardian')`, testTenantA, testUserID)
	exec(`INSERT INTO families(id,tenant_id,created_by,name) VALUES ($1,$2,$3,'Test')`, testFamilyID, testTenantA, testUserID)
	exec(`INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES ($1,$2,$3)`, testTenantA, testFamilyID, testUserID)
	_, registration := registration(t, device.Code{ID: streamDevice})
	exec(`INSERT INTO devices(id,tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
       VALUES($1,$2,$3,$4,'Test','1.0.0',$5,'pairing-v1')`, streamDevice, testTenantA, testFamilyID, testUserID, registration.PublicKey)
	exec(`INSERT INTO location_consents(device_id,requested_by,version,history_days) VALUES($1,$2,'location-v1',1)`, streamDevice, testUserID)
	seedSession(t, pool, testUserID, "viewer", false)
	return pool
}

func dialStream(t *testing.T, server *httptest.Server, topic string, want int) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const panel = testTenantPath + testTenantA + "/families/" + testFamilyID + "/devices/" + streamDevice
	conn, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+panel+"/"+topic+"/events",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"http://localhost:3001"}, "Cookie": {"apu_session=viewer"}}})
	if conn != nil {
		t.Cleanup(func() { _ = conn.CloseNow() })
	}
	if res == nil || res.StatusCode != want || (err != nil) != (want != 101) {
		t.Fatalf("socket admission: want %d, err=%v", want, err)
	}
	return conn
}

func assertStream(t *testing.T, conn *websocket.Conn, closed bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	typ, data, err := conn.Read(ctx)
	if closed {
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("expected immediate access closure, got %v", err)
		}
	} else if err != nil || typ != websocket.MessageText || string(data) != "refresh" {
		t.Fatalf("expected payload-free invalidation: %v", err)
	}
}

func TestSharedViewerSlotsAndLogoutPostgres(t *testing.T) {
	pool := streamDatabase(t)
	a, first := viewerInstance(t, pool)
	defer first.Close()
	_, second := viewerInstance(t, secondPool(t, pool))
	defer second.Close()
	viewers := make([]*websocket.Conn, 0, realtime.MaxPerUser)
	for i := range realtime.MaxPerUser {
		endpoint, topic := first, "locations"
		if i%2 != 0 {
			endpoint, topic = second, "usage"
		}
		viewers = append(viewers, dialStream(t, endpoint, topic, 101))
	}
	dialStream(t, first, "usage", 429)
	dialStream(t, second, "locations", 429)
	// The first node commits the revocation. The second must close all
	// matching viewers without waiting for the 25-second heartbeat.
	w := familyRequest(first.Config.Handler, "viewer", "POST", "/api/v1/auth/logout", "", familyCSRF, "")
	if w.Code != 204 {
		t.Fatalf("logout: %d", w.Code)
	}
	for _, v := range viewers {
		assertStream(t, v, true)
	}
	dialStream(t, second, "usage", 401)
	if !a.live.bus.Connected() {
		t.Fatal("listener unexpectedly offline")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var n int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM websocket_slots").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("leaked slots after logout")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSharedLeaseOwnershipPostgres(t *testing.T) {
	pool := streamDatabase(t)
	a, first := viewerInstance(t, pool)
	defer first.Close()
	b, second := viewerInstance(t, secondPool(t, pool))
	defer second.Close()
	ctx := t.Context()
	start := make(chan struct{})
	leases := make(chan *realtime.Lease, 24)
	var wg sync.WaitGroup
	for i := range cap(leases) {
		bus := a.live.bus
		if i%2 != 0 {
			bus = b.live.bus
		}
		wg.Go(func() {
			<-start
			l, err := bus.Acquire(ctx, testUserID)
			if err == nil {
				leases <- l
			} else if !errors.Is(err, realtime.ErrFull) {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	close(leases)
	if len(leases) != realtime.MaxPerUser {
		t.Fatalf("admitted %d of 24", len(leases))
	}
	if _, err := pool.Exec(ctx, "UPDATE websocket_slots SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	replacement, err := a.live.bus.Acquire(ctx, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err = realtime.ExpireSlots(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for stale := range leases {
		if stale.Check(ctx, true) == nil {
			t.Fatal("revived old lease")
		}
		if err = stale.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if replacement.Check(ctx, true) != nil {
		t.Fatal("old owner displaced a live viewer")
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM websocket_slots").Scan(&count); err != nil || count != 1 {
		t.Fatal("expired lease cleanup")
	}
	if err = replacement.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestListenerRecoveryPostgres(t *testing.T) {
	pool := streamDatabase(t)
	b, second := viewerInstance(t, secondPool(t, pool))
	defer second.Close()
	viewer := dialStream(t, second, "usage", 101)
	// Terminate only our dedicated listener in the randomized scratch DB.
	const disconnect = `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
        WHERE datname=current_database() AND current_database() LIKE 'apu_family_%'
        AND usename=current_user AND application_name='apu-realtime'`
	var stopped bool
	if err := pool.QueryRow(t.Context(), disconnect).Scan(&stopped); err != nil || !stopped {
		t.Fatal("test disconnect failed")
	}
	assertStream(t, viewer, false)
	if !b.live.bus.Connected() {
		t.Fatal("listener did not return")
	}
	a, first := viewerInstance(t, pool)
	defer first.Close()
	a.live.publish(realtime.Usage, streamDevice)
	assertStream(t, viewer, false)
	if _, err := pool.Exec(t.Context(), "DELETE FROM family_guardians WHERE user_id=$1", testUserID); err != nil {
		t.Fatal(err)
	}
	a.live.publish(realtime.Family, testFamilyID)
	assertStream(t, viewer, true)
}

func TestStreamSessionRotationAndShutdownPostgres(t *testing.T) {
	pool := streamDatabase(t)
	a, first := viewerInstance(t, pool)
	defer first.Close()
	b, second := viewerInstance(t, secondPool(t, pool))
	defer second.Close()
	v := dialStream(t, second, "usage", 101)
	ctx := t.Context()
	var seen time.Time
	if err := pool.QueryRow(ctx, "SELECT last_seen_at FROM sessions").Scan(&seen); err != nil {
		t.Fatal(err)
	}
	a.live.publish(realtime.Usage, streamDevice)
	assertStream(t, v, false)
	var same bool
	if err := pool.QueryRow(ctx, "SELECT last_seen_at=$1 FROM sessions", seen).Scan(&same); err != nil || !same {
		t.Fatal("passive notification recorded as user activity")
	}
	// Renewal keeps the session ID but changes the credential.
	var id string
	if err := pool.QueryRow(ctx, "UPDATE sessions SET token_hash=sha256('updated'::bytea) RETURNING id::text").Scan(&id); err != nil {
		t.Fatal(err)
	}
	a.live.publish(realtime.Session, id)
	assertStream(t, v, true)
	seedSession(t, pool, testUserID, "viewer", false)
	dialStream(t, second, "usage", 101)
	b.live.bus.Close()
	b.live.drain()
	dialStream(t, second, "locations", 503)
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM websocket_slots").Scan(&n); err != nil || n != 0 {
		t.Fatal("stale socket after graceful shutdown")
	}
	if _, err := pool.Exec(ctx, "DROP TABLE websocket_slots"); err != nil {
		t.Fatal(err)
	}
	dialStream(t, first, "locations", 503)
}
