package database

import (
	"context"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"
)

func automaticMigrations(environment string) bool {
	switch strings.TrimSpace(environment) {
	case "", "local", "test", "ci":
		return true
	}
	return false
}

// OpenAPI leaves DDL to apu-migrate in staging and production. Validate each
// new connection so a pool reconnect cannot silently acquire owner rights.
func OpenAPI(ctx context.Context, config *pgxpool.Config, environment string) (*pgxpool.Pool, error) {
	if automaticMigrations(environment) {
		return Open(ctx, config)
	}
	cfg := config.Copy()
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return checkPolicy(conn.QueryRow(ctx, runtimePolicy, conn.Config().User, true))
	}
	return openPrepared(ctx, cfg)
}

// CheckAPIRole also covers grants changed after a connection entered the pool.
func CheckAPIRole(ctx context.Context, pool *pgxpool.Pool, environment string) error {
	if automaticMigrations(environment) {
		return nil
	}
	return checkPolicy(pool.QueryRow(ctx, runtimePolicy, pool.Config().ConnConfig.User, true))
}

func checkPolicy(row pgx.Row) error {
	var safe bool
	if err := row.Scan(&safe); err != nil || !safe {
		return errors.New("PostgreSQL API role violates deployment policy")
	}
	return nil
}

// OpenAdmin uses a distinct bootstrap credential with permission to set
// users.platform_role. It must never implicitly migrate a deployed database.
func OpenAdmin(ctx context.Context, cfg *pgxpool.Config, environment string) (*pgxpool.Pool, error) {
	if automaticMigrations(environment) {
		return Open(ctx, cfg)
	}
	return openPrepared(ctx, cfg)
}

func openPrepared(ctx context.Context, cfg *pgxpool.Config) (*pgxpool.Pool, error) {
	pool, err := connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = verifySchema(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// Goose's version helpers can create the history table, even for a read.
// Compare the applied versions with the embedded release without any DDL.
func verifySchema(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		return errors.New("missing embedded migrations")
	}
	want := make([]int64, 0, len(files))
	for _, name := range files {
		n, err := goose.NumericComponent(name)
		if err != nil {
			return err
		}
		want = append(want, n)
	}
	slices.Sort(want)
	var got []int64
	err = pool.QueryRow(ctx, `SELECT array_agg(version_id ORDER BY version_id)
		FROM public.goose_db_version WHERE version_id > 0 AND is_applied`).Scan(&got)
	if err != nil || !slices.Equal(got, want) {
		return errors.New("database migrations do not match this release")
	}
	return nil
}

var simpleRole = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Prepare applies the release with the migration account, then grants
// privileges to an existing, separate, unprivileged login in one transaction.
// The API's password is neither needed nor provided to this process.
func Prepare(ctx context.Context, cfg *pgxpool.Config, role string) error {
	if !simpleRole.MatchString(role) || role == "public" || strings.HasPrefix(role, "pg_") || role == cfg.ConnConfig.User {
		return errors.New("invalid runtime role")
	}
	pool, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	var eligible bool
	if err := pool.QueryRow(ctx, eligibleLogin, role).Scan(&eligible); err != nil || !eligible {
		return errors.New("runtime login must be separate and unprivileged")
	}
	if err = migrate(ctx, cfg); err != nil {
		return err
	}
	if err = verifySchema(ctx, pool); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		sql := strings.ReplaceAll(runtimeGrants, "@role", pgx.Identifier{role}.Sanitize())
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
		return checkPolicy(tx.QueryRow(ctx, runtimePolicy, role, false))
	})
}

// Deployment roles are dedicated logins. Memberships could confer ownership
// through SET ROLE even when privileges are not inherited by default.
const eligibleLogin = `SELECT r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole
	OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
	AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member=r.oid)
	AND NOT has_database_privilege(r.oid, current_database(), 'CREATE,TEMPORARY')
	AND NOT has_schema_privilege(r.oid, 'public', 'CREATE')
	AND NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='public' AND nspowner=r.oid)
	AND NOT EXISTS (SELECT FROM pg_database WHERE datname=current_database() AND datdba=r.oid)
	FROM pg_roles r WHERE r.rolname=$1`

const runtimePolicy = `SELECT (` + eligibleLogin + `)
	AND current_user=session_user
	AND (NOT $2::boolean OR current_user=$1)
	AND NOT EXISTS (SELECT FROM pg_class c WHERE c.relnamespace='public'::regnamespace
		AND c.relkind IN ('r','p','S') AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=$1))
	AND NOT EXISTS (SELECT FROM pg_class c WHERE c.relnamespace='public'::regnamespace
		AND c.relkind IN ('r','p') AND has_table_privilege($1::name,c.oid,'TRUNCATE,TRIGGER'))
	AND NOT has_any_column_privilege($1::name,'public.audit_log','UPDATE')
	AND NOT has_table_privilege($1::name,'public.audit_log','DELETE')
	AND NOT has_column_privilege($1::name,'public.users','platform_role','INSERT,UPDATE')
	AND NOT has_any_column_privilege($1::name,'public.goose_db_version','INSERT,UPDATE')
	AND NOT has_table_privilege($1::name,'public.goose_db_version','DELETE')
	AND NOT has_any_column_privilege($1::name,'public.simulated_payments','INSERT,UPDATE')
	AND NOT has_table_privilege($1::name,'public.simulated_payments','DELETE')
	AND NOT has_column_privilege($1::name,'public.usage_reports','ciphertext','SELECT')
	AND NOT has_column_privilege($1::name,'public.limit_proposals','ciphertext','SELECT')
	AND has_table_privilege($1::name,'public.goose_db_version','SELECT')
	AND has_table_privilege($1::name,'public.audit_log','INSERT')
	AND has_table_privilege($1::name,'public.attempt_windows','UPDATE')`

// Explicit lists avoid granting privileges over future tables. PostgreSQL
// row locks require UPDATE on at least one column of each locked relation.
const runtimeGrants = `
GRANT USAGE ON SCHEMA public TO @role;
GRANT SELECT ON public.goose_db_version, public.simulated_payments TO @role;
GRANT SELECT, INSERT ON public.audit_log, public.geofence_events TO @role;
GRANT SELECT, INSERT (email, display_name, password_hash, status),
	UPDATE (display_name, password_hash, status, password_changed_at, updated_at,
		mfa_secret_encrypted, mfa_enabled_at, mfa_last_used_step, auth_version)
	ON public.users TO @role;
GRANT SELECT, INSERT, UPDATE ON public.tenants, public.tenant_users, public.sessions,
	public.user_invitations, public.password_reset_tokens, public.auth_challenges,
	public.families, public.subscriptions, public.devices, public.location_consents TO @role;
GRANT SELECT, INSERT, UPDATE, DELETE ON public.attempt_windows, public.websocket_slots,
	public.pairing_codes, public.geofences, public.mfa_recovery_codes TO @role;
GRANT SELECT, INSERT, DELETE ON public.device_nonces, public.family_guardians TO @role;
GRANT UPDATE (created_at) ON public.family_guardians TO @role;
GRANT SELECT, INSERT, UPDATE (received_at) ON public.location_samples TO @role;
GRANT SELECT, INSERT, UPDATE (expires_at) ON public.location_batches TO @role;
-- Device unlink triggers must clear these rows even while sharing is disabled.
GRANT SELECT (device_id, day), DELETE ON public.usage_reports TO @role;
GRANT SELECT (device_id), DELETE ON public.limit_proposals TO @role;`
