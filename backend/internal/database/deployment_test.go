package database

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDeploymentConfig(t *testing.T) {
	for _, env := range []string{"production", "staging"} {
		if automaticMigrations(env) {
			t.Fatalf("implicit migration enabled in %s", env)
		}
		cfg, err := ParseConfig("postgres://owner@db.invalid/apu?sslmode=verify-full&search_path=other", env)
		if err != nil || cfg.ConnConfig.RuntimeParams["search_path"] != "public" {
			t.Fatal("unexpected search path")
		}
		for _, name := range []string{"", "public", "pg_monitor", "owner", "app role", "app,other", "app;other", strings.Repeat("x", 64)} {
			if err := Prepare(t.Context(), cfg, name); err == nil || err.Error() != "invalid runtime role" {
				t.Fatal("invalid runtime role must fail before connecting")
			}
		}
	}
}

// A temporary login is required to exercise the effective privileges of a
// real connection, including the reconnect hook. Drop it after the scratch
// database and all its role dependencies have been removed.
func TestDeployedDatabaseRoles(t *testing.T) {
	if os.Getenv("APU_TEST_DATABASE_ROLES") != "true" {
		t.Skip("requires an isolated cluster with permission to create temporary logins")
	}
	ctx := t.Context()
	role := "apu_app_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{role}.Sanitize()
	created := false
	t.Cleanup(func() {
		if !created {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		admin, err := pgx.Connect(cleanup, os.Getenv("APU_TEST_DATABASE_URL"))
		if err != nil {
			t.Error("could not connect to remove test role")
			return
		}
		defer admin.Close(cleanup)
		if _, err = admin.Exec(cleanup, "DROP ROLE "+quoted); err != nil {
			t.Error("could not remove temporary role")
		}
	})
	dsn := scratchDatabase(t)
	owner, err := ParseConfig(dsn, "test")
	if err != nil {
		t.Fatal(err)
	}
	db, err := pgx.ConnectConfig(ctx, owner.ConnConfig)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close(ctx)
	api := owner.Copy()
	api.ConnConfig.User = role
	api.ConnConfig.Password = rand.Text()
	if _, err = db.Exec(ctx, "CREATE ROLE "+quoted+" LOGIN PASSWORD '"+api.ConnConfig.Password+"'"); err != nil {
		t.Fatal("could not create disposable test login")
	}
	created = true
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	reject := func() {
		t.Helper()
		if pool, err := OpenAPI(ctx, api, "production"); err == nil {
			pool.Close()
			t.Fatal("accepted unsafe or unprepared deployment")
		}
	}
	reject()
	if pool, err := OpenAdmin(ctx, owner, "staging"); err == nil {
		pool.Close()
		t.Fatal("administration created missing schema")
	}
	var empty bool
	if err = db.QueryRow(ctx, "SELECT to_regclass('public.goose_db_version') IS NULL").Scan(&empty); err != nil || !empty {
		t.Fatal("opening an unprepared deployment wrote migration history")
	}
	target := pgx.Identifier{owner.ConnConfig.Database}.Sanitize()
	exec("REVOKE ALL ON DATABASE " + target + " FROM PUBLIC")
	exec("REVOKE CREATE ON SCHEMA public FROM PUBLIC")
	exec("GRANT CONNECT ON DATABASE " + target + " TO " + quoted)
	for range 2 {
		if err := Prepare(ctx, owner, role); err != nil {
			t.Fatalf("migration and grants: %v", err)
		}
	}
	if pool, err := OpenAPI(ctx, owner, "production"); err == nil {
		pool.Close()
		t.Fatal("accepted migration account as API login")
	}
	check := func() {
		t.Helper()
		pool, err := OpenAPI(ctx, api, "staging")
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		for _, sql := range []string{
			"INSERT INTO audit_log(action,resource_type) VALUES('test','test')",
			"SELECT id FROM users FOR UPDATE",
			"SELECT device_id FROM location_samples FOR SHARE",
			"SELECT receipt FROM location_batches FOR UPDATE",
			"SELECT 1 FROM usage_reports WHERE device_id IS NOT NULL AND day <= now()::date",
			"SELECT user_id FROM family_guardians FOR SHARE",
		} {
			if _, err := pool.Exec(ctx, sql); err != nil {
				t.Errorf("required permission unavailable: %v", err)
			}
		}
	}
	check()
	for _, grant := range []string{
		"UPDATE (action) ON audit_log", "DELETE ON audit_log", "TRUNCATE ON sessions",
		"INSERT (platform_role) ON users", "UPDATE (platform_role) ON users",
		"UPDATE ON goose_db_version", "CREATE ON SCHEMA public",
		"TEMPORARY ON DATABASE " + target, "INSERT ON simulated_payments",
		"SELECT (ciphertext) ON usage_reports", "SELECT (ciphertext) ON limit_proposals",
	} {
		exec("GRANT " + grant + " TO " + quoted)
		reject()
		exec("REVOKE " + grant + " FROM " + quoted)
	}
	exec("UPDATE goose_db_version SET is_applied=false WHERE version_id=3")
	reject()
	exec("UPDATE goose_db_version SET is_applied=true WHERE version_id=3")
	check()
}
