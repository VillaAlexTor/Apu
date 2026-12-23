package httpapi

import (
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Exercise a real upgrade and rollback in the disposable database. Open set up
// Goose with the same embedded migrations that the application deploys.
func TestSubscriptionMigrationPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	if err := goose.DownToContext(ctx, db, "migrations", 4); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,slug,name) VALUES ($1,'first','Primera'),($2,'second','Segunda')`, testTenantA, testTenantB)
	exec(`INSERT INTO users(id,email,display_name) VALUES ($1,'one@example.invalid','One')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'tenant_owner')`, testTenantA, testUserID)
	exec(`INSERT INTO families(tenant_id,created_by,name)
          SELECT $1,$2,'Familia '||n FROM generate_series(1,21) n`, testTenantA, testUserID)
	for i := range 2 {
		if err := goose.UpToContext(ctx, db, "migrations", 5); err != nil {
			t.Fatal(err)
		}
		var count, large, standard int
		err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM families),
            count(*) FILTER (WHERE tenant_id=$1 AND plan_code='professional'),
            count(*) FILTER (WHERE tenant_id=$2 AND plan_code='family')
            FROM subscriptions WHERE status='trial' AND period_end-period_start=interval '336 hours'`,
			testTenantA, testTenantB).Scan(&count, &large, &standard)
		if err != nil || count != 21 || large != 1 || standard != 1 {
			t.Fatalf("upgrade %d: count=%d, large=%d, standard=%d, err=%v", i, count, large, standard, err)
		}
		if err := goose.DownToContext(ctx, db, "migrations", 4); err != nil {
			t.Fatal(err)
		}
	}
}
