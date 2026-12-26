package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
)

// This test deliberately rolls back DDL. Connect only to a fresh database
// named by this test, never run a migration against the source URL.
func TestLocationMigrationRoundTrip(t *testing.T) {
	dsn := scratchDatabase(t)
	base, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(base.Path, "/")
	ctx := t.Context()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var actual string
	if err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&actual); err != nil || actual != name {
		t.Fatal("unexpected migration target")
	}
	testLocationSchema(t, db)
}

func scratchDatabase(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("APU_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a temporary PostgreSQL test cluster")
	}
	base, err := url.Parse(dsn)
	if err != nil || (base.Scheme != "postgres" && base.Scheme != "postgresql") || base.Query().Has("dbname") {
		t.Fatal("expected a PostgreSQL URL with the database in the path")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("could not connect to the test cluster")
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	name := "apu_ddl_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+quoted); err != nil {
			t.Error(err)
		}
	})
	base.Path = "/" + name
	return base.String()
}

// Goose can retry table creation after a collision, so checking only the
// final schema misses the initial PostgreSQL error.
type migrationTrace struct{ t *testing.T }

func (migrationTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (m migrationTrace) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	var pg *pgconn.PgError
	if errors.As(data.Err, &pg) && (pg.Code == "23505" || pg.Code == "42P07") {
		m.t.Errorf("concurrent DDL collision, SQLSTATE %s", pg.Code)
	}
}

func TestConcurrentMigrationStartup(t *testing.T) {
	dsn := scratchDatabase(t)
	ctx := t.Context()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 3 {
		wg.Go(func() {
			<-start
			cfg, err := ParseConfig(dsn, "test")
			if err != nil {
				t.Error(err)
				return
			}
			cfg.ConnConfig.Tracer = migrationTrace{t}
			pool, err := Open(ctx, cfg)
			if err != nil {
				t.Error(err)
				return
			}
			defer pool.Close()
			var n int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM goose_db_version WHERE version_id=16 AND is_applied").Scan(&n); err != nil || n != 1 {
				t.Errorf("concurrent migration: count=%d err=%v", n, err)
			}
		})
	}
	close(start)
	wg.Wait()
}

func testLocationSchema(t *testing.T, db *sql.DB) {
	ctx := t.Context()
	var err error
	goose.SetBaseFS(migrations)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(goose.SetDialect("postgres"))
	check(goose.UpToContext(ctx, db, "migrations", 9))
	_, err = db.ExecContext(ctx, `DO $$
 DECLARE tenant uuid; member uuid; fam uuid; phone uuid;
 BEGIN
 INSERT INTO tenants(slug,name) VALUES ('migration','Synthetic') RETURNING id INTO tenant;
 INSERT INTO subscriptions(tenant_id) VALUES(tenant);
 INSERT INTO users(email,display_name) VALUES('ddl@example.invalid','Test') RETURNING id INTO member;
 INSERT INTO tenant_users(tenant_id,user_id,role) VALUES(tenant,member,'tenant_owner');
 INSERT INTO families(tenant_id,name,created_by) VALUES(tenant,'Test',member) RETURNING id INTO fam;
 INSERT INTO devices(tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
 VALUES(tenant,fam,member,'Synthetic','0.1.0',decode('01','hex'),'pairing-v1') RETURNING id INTO phone;
 INSERT INTO location_consents(device_id,requested_by,version,granted_at,revoked_at)
 VALUES(phone,member,'location-v1',clock_timestamp()+interval '1 second',clock_timestamp()+interval '2 seconds');
 INSERT INTO location_consents(device_id,requested_by,version) VALUES(phone,member,'location-v1');
 END $$`)
	check(err)
	check(goose.UpContext(ctx, db, "migrations"))
	var pending, closed int
	check(db.QueryRowContext(ctx, `SELECT max(history_days) FILTER(WHERE granted_at IS NULL),max(history_days) FILTER(WHERE revoked_at IS NOT NULL) FROM location_consents`).Scan(&pending, &closed))
	if pending != 7 || closed != 30 {
		t.Fatalf("wrong upgraded windows %d and %d", pending, closed)
	}
	var revision int64
	check(db.QueryRowContext(ctx, "SELECT usage_revision FROM devices").Scan(&revision))
	if revision != 1 {
		t.Fatal("existing device missing initial reporting revision")
	}
	_, err = db.ExecContext(ctx, `INSERT INTO usage_reports(device_id,day,report_id,consent_version,ciphertext)
        SELECT id,current_date,gen_random_uuid(),'usage-v1',decode(repeat('01',40),'hex') FROM devices`)
	check(err)
	check(goose.DownToContext(ctx, db, "migrations", 12))
	var usageRemoved bool
	check(db.QueryRowContext(ctx, `SELECT to_regclass('usage_reports') IS NULL
        AND to_regclass('limit_proposals') IS NULL
        AND NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='devices' AND column_name='limit_revision')
        AND NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='devices' AND column_name='usage_revision')
        AND NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname='erase_unlinked_usage')
        AND EXISTS (SELECT 1 FROM devices) AND EXISTS (SELECT 1 FROM location_consents)`).Scan(&usageRemoved))
	if !usageRemoved {
		t.Fatal("report rollback left schema or removed an existing device")
	}
	check(goose.DownToContext(ctx, db, "migrations", 8))
	var cleared bool
	check(db.QueryRowContext(ctx, `SELECT to_regclass('location_consents') IS NULL AND to_regclass('location_samples') IS NULL
 AND to_regclass('geofences') IS NULL AND to_regclass('geofence_events') IS NULL AND to_regclass('location_batches') IS NULL
 AND to_regclass('devices') IS NOT NULL`).Scan(&cleared))
	if !cleared {
		t.Fatal("location rollback left unexpected tables")
	}
	check(goose.UpContext(ctx, db, "migrations"))
	version, err := goose.GetDBVersionContext(ctx, db)
	check(err)
	if version < 16 {
		t.Fatal("failed to reapply location schema")
	}
}
