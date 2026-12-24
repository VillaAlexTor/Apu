package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
)

func TestMaintenancePostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Prueba','prueba')`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name) VALUES ($1,'test@example.invalid','Prueba')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'tenant_owner')`, testTenantA, testUserID)
	for n, age := range []time.Duration{4 * time.Hour, 2 * time.Hour, 30 * time.Minute, -time.Hour} {
		expiry := time.Now().Add(-age)
		created := expiry.Add(-time.Hour)
		token := testDigest(string(rune('a' + n)))
		exec(`INSERT INTO attempt_windows(bucket,attempts,expires_at) VALUES ($1,1,$2)`, token, expiry.Add(time.Hour))
		exec(`INSERT INTO sessions(user_id,token_hash,csrf_hash,created_at,expires_at)
   VALUES ($1,$2,$2,$3,$4)`, testUserID, token, created, expiry)
		exec(`INSERT INTO password_reset_tokens(user_id,token_hash,created_at,expires_at)
   VALUES ($1,$2,$3,$4)`, testUserID, token, created, expiry)
		exec(`INSERT INTO auth_challenges(user_id,purpose,token_hash,created_at,expires_at,pending_secret_encrypted)
   VALUES ($1,'mfa_enroll',$2,$3,$4,$2)`, testUserID, token, created, expiry)
		var fam, device string
		err := pool.QueryRow(ctx, `INSERT INTO families(tenant_id,created_by,name)
   VALUES ($1,$2,'Familia') RETURNING id::text`, testTenantA, testUserID).Scan(&fam)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO pairing_codes(tenant_id,family_id,issuer_id,issuer_role,selector_hash,code_hash,created_at,expires_at)
   VALUES ($1,$2,$3,'tenant_owner',$4,$4,$5,$6)`, testTenantA, fam, testUserID, token, created, expiry)
		err = pool.QueryRow(ctx, `INSERT INTO devices(tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
   VALUES ($1,$2,$3,'Teléfono','1.0',$4,'pairing-v1') RETURNING id::text`, testTenantA, fam, testUserID, token).Scan(&device)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO device_nonces(device_id,nonce,expires_at) VALUES ($1,gen_random_uuid(),$2)`, device, expiry)
	}

	counts := func(apply bool, limit int, want int64) {
		t.Helper()
		result, err := maintenance.Expire(ctx, pool, limit, apply)
		if err != nil || len(result) != 10 || result["limit_proposals"] != 0 || result["location_samples"] != 0 || result["location_batches"] != 0 || result["usage_reports"] != 0 {
			t.Fatalf("unexpected batch: %v, %v", result, err)
		}
		for name, n := range result {
			if name != "limit_proposals" && name != "usage_reports" && name != "location_samples" && name != "location_batches" && n != want {
				t.Fatalf("category %s: want %d, got %d", name, want, n)
			}
		}
	}
	for _, size := range []int{0, -1, 1001} {
		if _, err := maintenance.Expire(ctx, pool, size, true); err == nil {
			t.Fatalf("allowed batch size %d", size)
		}
	}
	counts(false, 10, 2)
	counts(false, 1, 1)
	exec(`ALTER TABLE audit_log ADD CONSTRAINT fail_batch CHECK (resource_type<>'maintenance') NOT VALID`)
	if _, err := maintenance.Expire(ctx, pool, 1, true); err == nil {
		t.Fatal("committed batch without audit")
	}
	exec(`ALTER TABLE audit_log DROP CONSTRAINT fail_batch`)
	counts(false, 10, 2)
	counts(true, 1, 1)
	counts(false, 10, 1)

	// A request holding an expired row must not keep maintenance waiting.
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, `SELECT id FROM sessions WHERE expires_at<now()-interval '1 hour' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	limited, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	batch, err := maintenance.Expire(limited, pool, 10, true)
	if err != nil || batch["sessions"] != 0 || batch["device_nonces"] != 1 {
		t.Fatalf("locked row not skipped: %v, %v", batch, err)
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	batch, err = maintenance.Expire(ctx, pool, 10, true)
	if err != nil || batch["sessions"] != 1 || batch["device_nonces"] != 0 {
		t.Fatalf("resume failed: %v, %v", batch, err)
	}
	counts(true, 10, 0)
	var remaining []int64
	err = pool.QueryRow(ctx, `SELECT ARRAY[
 (SELECT count(*) FROM sessions), (SELECT count(*) FROM password_reset_tokens),
 (SELECT count(*) FROM auth_challenges), (SELECT count(*) FROM pairing_codes),
 (SELECT count(*) FROM device_nonces), (SELECT count(*) FROM devices),
 (SELECT count(*) FROM audit_log WHERE action='maintenance.expired_removed')]`).Scan(&remaining)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int64{2, 2, 2, 2, 2, 4, 3} {
		if remaining[i] != want {
			t.Fatalf("unexpected retention or audit counts: %v", remaining)
		}
	}
}
