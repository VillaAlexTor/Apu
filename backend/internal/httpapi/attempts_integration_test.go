package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/jackc/pgx/v5/pgxpool"
)

func secondPool(t *testing.T, first *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.NewWithConfig(t.Context(), first.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestSharedAttemptWindowsPostgres(t *testing.T) {
	ctx := t.Context()
	pool := familyTestDatabase(t)
	second := secondPool(t, pool)
	a, b := testAttempts(t, pool), testAttempts(t, second)
	if err := a.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	readOnly := pool.Config()
	readOnly.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	replica, err := pgxpool.NewWithConfig(ctx, readOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	if err := replica.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := testAttempts(t, replica).Ready(ctx); err == nil {
		t.Fatal("read-only connection reported ready")
	}

	const scope, key = "test", "user@example.invalid"
	const window = 15 * time.Minute
	const limit = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan bool, 48)
	for i := range cap(results) {
		store := a
		if i%2 != 0 {
			store = b
		}
		wg.Go(func() {
			<-start
			allowed, err := store.Allow(ctx, scope, key, limit, window)
			if err != nil {
				t.Error(err)
			}
			results <- allowed
		})
	}
	close(start)
	wg.Wait()
	close(results)
	var n int
	for allowed := range results {
		if allowed {
			n++
		}
	}
	if n != limit {
		t.Fatalf("admitted %d of %d", n, limit)
	}
	var deadline time.Time
	var count, length int
	if err := pool.QueryRow(ctx, "SELECT expires_at, attempts, octet_length(bucket) FROM attempt_windows").Scan(&deadline, &count, &length); err != nil || count != limit || length != 32 {
		t.Fatalf("counter persisted incorrectly: %v", err)
	}
	restarted := testAttempts(t, secondPool(t, pool))
	if ok, err := restarted.Allow(ctx, scope, key, limit, window); err != nil || ok {
		t.Fatalf("restart cleared a live counter: %v", err)
	}
	var unchanged bool
	if err := pool.QueryRow(ctx, "SELECT expires_at=$1 AND attempts=$2 FROM attempt_windows", deadline, limit).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("denial changed the counter or extended expiry")
	}
	if _, err := pool.Exec(ctx, "UPDATE attempt_windows SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.Allow(ctx, scope, key, limit, window); err != nil || !ok {
		t.Fatalf("expired window: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT attempts FROM attempt_windows WHERE expires_at > now()").Scan(&count); err != nil || count != 1 {
		t.Fatal("expired window not replaced")
	}
	if ok, err := a.Allow(ctx, "isolated", key, 1, window); err != nil || !ok {
		t.Fatalf("namespace overlap: %v", err)
	}
	if ok, err := a.Allow(ctx, scope, "another", 1, window); err != nil || !ok {
		t.Fatalf("key overlap: %v", err)
	}
	if err := b.Reset(ctx, scope, key, "another"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM attempt_windows").Scan(&count); err != nil || count != 1 {
		t.Fatal("incorrect multi-key reset")
	}
	if ok, err := a.Allow(ctx, "isolated", key, 1, window); err != nil || ok {
		t.Fatal("reset affected another namespace")
	}

	// A lock timeout must never grant access, nor consume an attempt.
	lock, err := second.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, "SELECT bucket FROM attempt_windows FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	timeout, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if ok, err := a.Allow(timeout, "isolated", key, 2, window); err == nil || ok {
		t.Fatal("admitted request while blocked")
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.Allow(ctx, "isolated", key, 2, window); err != nil || !ok {
		t.Fatal("timeout consumed a slot")
	}
}

func TestSharedAttemptsAcrossAPIsPostgres(t *testing.T) {
	ctx := t.Context()
	pool := familyTestDatabase(t)
	second := secondPool(t, pool)
	boot := func(p *pgxpool.Pool) http.Handler {
		s, err := New(identity.NewStore(p), nil, nil, device.NewStore(p), slog.New(slog.NewTextHandler(io.Discard, nil)), Config{
			Attempts: testAttempts(t, p), SessionTTL: time.Hour,
		})
		if err != nil {
			t.Fatal(err)
		}
		return s.Handler(http.NotFound, http.NotFound)
	}
	servers := []http.Handler{boot(pool), boot(second)}
	const body = `{"email":"demo@example.invalid","password":"synthetic"}`
	for i := range 8 {
		w := authPost(servers[i%2], "login", body, "192.0.2.1:1234")
		if w.Code != 401 {
			t.Fatalf("login %d returned %d", i, w.Code)
		}
	}
	for _, tc := range []struct{ addr, data string }{
		{"192.0.2.2:1234", strings.Replace(body, "demo@", "DEMO@", 1)},
		{"192.0.2.1:5555", strings.Replace(body, "demo@", "other@", 1)},
	} {
		w := authPost(boot(second), "login", tc.data, tc.addr)
		if w.Code != 429 || w.Header().Get("Retry-After") != "900" {
			t.Fatal("login budget not shared")
		}
	}
	post := func(h http.Handler, path string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/"+path, strings.NewReader("{}"))
		r.RemoteAddr = "192.0.2.1:8080"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := range 12 {
		if code := post(servers[i%2], "pairing/preview"); code != 400 {
			t.Fatalf("preview: %d", code)
		}
	}
	if code := post(servers[1], "pairing/confirm"); code != 429 {
		t.Fatalf("pairing admission: %d", code)
	}
	if code := post(servers[1], "devices/not-an-id/disconnect"); code != 400 {
		t.Fatalf("disconnect shared budget: %d", code)
	}
	if _, err := pool.Exec(ctx, "DROP TABLE attempt_windows"); err != nil {
		t.Fatal(err)
	}
	if err := testAttempts(t, second).Ready(ctx); err == nil {
		t.Fatal("missing schema was ready")
	}
	for _, h := range servers {
		if code := post(h, "pairing/preview"); code != 503 {
			t.Fatalf("storage unavailable: %d", code)
		}
	}
}

func TestSharedMFAAndRecoveryPostgres(t *testing.T) {
	ctx := t.Context()
	pool := familyTestDatabase(t)
	other := secondPool(t, pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	key := make([]byte, 32)
	boot := func(p *pgxpool.Pool) http.Handler {
		s, err := New(identity.NewStore(p), nil, nil, nil, logger, Config{Attempts: testAttempts(t, p), MFAEncryptionKey: key, SessionTTL: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		return s.Handler(http.NotFound, http.NotFound)
	}
	httpA, httpB := boot(pool), boot(other)
	const email = "test@example.invalid"
	secret, _, err := identity.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := password.Hash(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO users(email,display_name,password_hash,platform_role) VALUES($1,'Test',$2,'platform_admin')`, email, hash); err != nil {
		t.Fatal(err)
	}
	users := identity.NewStore(pool)
	user, err := users.FindUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	makeChallenge := func() string {
		token, digest, err := identity.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		if err = users.CreateAuthChallenge(ctx, user, "mfa_enroll", digest, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		body := `{"challenge":"` + token + `"}`
		if w := authPost(httpA, "mfa/enroll", body, "192.0.2.1:8080"); w.Code != 200 {
			t.Fatalf("setup: %d", w.Code)
		}
		return body
	}
	// A new challenge does not renew the user's shared budget. Seed the
	// counter directly and use a missing code, never a real credential.
	counter := testAttempts(t, pool)
	for range 7 {
		if ok, err := counter.Allow(ctx, "auth", "mfa:"+user.ID, 8, 15*time.Minute); err != nil || !ok {
			t.Fatal("seed failed")
		}
	}
	if w := authPost(httpA, "mfa/enroll/confirm", makeChallenge(), "192.0.2.1:8080"); w.Code != 401 {
		t.Fatalf("missing code: %d", w.Code)
	}
	if w := authPost(httpB, "mfa/enroll/confirm", makeChallenge(), "192.0.2.2:8080"); w.Code != 429 {
		t.Fatalf("replacement challenge: %d", w.Code)
	}

	for range 4 {
		if ok, err := counter.Allow(ctx, "recovery", accountKey(email), 5, 15*time.Minute); err != nil || !ok {
			t.Fatal("seed recovery failed")
		}
	}
	first := authPost(httpA, "password/reset/request", `{"email":"TEST@example.invalid"}`, "192.0.2.1:8080")
	last := authPost(httpB, "password/reset/request", `{"email":"test@example.invalid"}`, "192.0.2.3:8080")
	var issued int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM password_reset_tokens").Scan(&issued); err != nil || issued != 1 || first.Code != 202 || last.Code != 202 || first.Body.String() != last.Body.String() {
		t.Fatal("recovery did not honor one shared account budget and a uniform response")
	}
}

func TestMaintenanceSkipsLockedAttemptPostgres(t *testing.T) {
	ctx := t.Context()
	pool := familyTestDatabase(t)
	if _, err := pool.Exec(ctx, `INSERT INTO attempt_windows VALUES
		(sha256('busy'::bytea),2,now()-interval '1 minute'),
		(sha256('free'::bytea),2,now()-interval '1 minute'),
		(sha256('live'::bytea),2,now()+interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT bucket FROM attempt_windows WHERE bucket=sha256('busy'::bytea) FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := maintenance.Expire(probe, pool, 10, false)
	if err != nil || rows["attempt_windows"] != 2 {
		t.Fatalf("expected both expired rows in preview: %v, %v", rows, err)
	}
	if removed, err := maintenance.ExpireAttempts(probe, pool); err != nil || removed != 1 {
		t.Fatalf("expected one unlocked row: %d, %v", removed, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err = maintenance.Expire(ctx, pool, 10, true)
	if err != nil || rows["attempt_windows"] != 1 {
		t.Fatal("did not resume cleanup")
	}
	var live int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM attempt_windows WHERE expires_at>now()").Scan(&live); err != nil || live != 1 {
		t.Fatal("lost live counter")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO attempt_windows
		SELECT sha256(i::text::bytea),1,now() FROM generate_series(1,$1::integer) i`, maintenance.MaxBatch+1); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []int64{maintenance.MaxBatch, 1, 0} {
		if n, err := maintenance.ExpireAttempts(ctx, pool); err != nil || n != expected {
			t.Fatalf("cleanup removed %d, want %d: %v", n, expected, err)
		}
	}
}
