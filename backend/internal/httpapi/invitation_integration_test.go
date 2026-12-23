package httpapi

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
)

func TestInvitationQuotaPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	operator := identity.User{ID: testUserID}
	exec(`INSERT INTO users(id,email,display_name,platform_role)
        VALUES ($1,'platform@example.invalid','Operator','platform_admin')`, operator.ID)
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'First','first'),($2,'Second','second')`, testTenantA, testTenantB)
	exec(`INSERT INTO subscriptions(tenant_id,plan_code) SELECT id,'basic' FROM tenants`)
	invite := func(tenant, email, token string, expected error) string {
		t.Helper()
		digest := sha256.Sum256([]byte(token))
		res, err := users.CreateInvitation(ctx, operator, tenant, email, "Prueba", "tenant_owner", digest[:], time.Now().Add(time.Hour))
		if !errors.Is(err, expected) {
			t.Fatalf("invite %s: got %v, want %v", token, err, expected)
		}
		return res.User.ID
	}
	count := func(tenantID string, want int) {
		t.Helper()
		list, err := users.PlatformTenants(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range list {
			if row.ID == tenantID {
				if row.UserCount != want {
					t.Fatalf("tenant reports %d seats, want %d", row.UserCount, want)
				}
				return
			}
		}
		t.Fatal("missing tenant")
	}
	const email = "test@example.invalid"
	userID := invite(testTenantA, email, "original", nil)
	count(testTenantA, 1)
	invite(testTenantA, "other@example.invalid", "full", subscription.ErrUserLimit)
	invite(testTenantB, email, "parallel", identity.ErrConflict)
	var oldID string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM user_invitations WHERE user_id=$1", userID).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	if err := users.RevokeInvitation(ctx, operator, oldID); err != nil {
		t.Fatal(err)
	}
	count(testTenantA, 0)
	digest := sha256.Sum256([]byte("reissued"))
	reissued, err := users.CreateInvitation(ctx, operator, testTenantA, email, "Nombre corregido", "tenant_owner", digest[:], time.Now().Add(time.Hour))
	if err != nil || reissued.User.ID != userID || reissued.User.DisplayName != "Nombre corregido" {
		t.Fatalf("reissued invitation did not correct the same unclaimed account: %v", err)
	}
	if err := users.RevokeInvitation(ctx, operator, oldID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("stale revocation: %v", err)
	}
	count(testTenantA, 1)
	exec(`UPDATE user_invitations SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day' WHERE user_id=$1`, userID)
	count(testTenantA, 0)
	invite(testTenantA, email, "retry", nil)
	count(testTenantA, 1)
	if err := users.ActivateInvitation(ctx, "reissued", "invalid"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("old token: %v", err)
	}
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role,status) VALUES($1,$2,'guardian','invited')`, testTenantB, userID)
	exec(`UPDATE subscriptions SET paused=true WHERE tenant_id=$1`, testTenantA)
	if err := users.ActivateInvitation(ctx, "retry", "invalid"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("paused tenant: %v", err)
	}
	exec(`UPDATE subscriptions SET paused=false WHERE tenant_id=$1`, testTenantA)
	if err := users.ActivateInvitation(ctx, "retry", "test-hash"); err != nil {
		t.Fatal(err)
	}
	if err := users.ActivateInvitation(ctx, "retry", "replacement"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("replay: %v", err)
	}
	roles, err := users.Memberships(ctx, userID)
	if err != nil || len(roles) != 1 || roles[0].TenantID != testTenantA {
		t.Fatalf("wrong membership after activation: %+v %v", roles, err)
	}
	count(testTenantB, 0)
	invite(testTenantB, "platform@example.invalid", "platform", identity.ErrConflict)
	second := invite(testTenantB, "blocked@example.invalid", "blocked", nil)
	exec("UPDATE users SET status='suspended' WHERE id=$1", second)
	if err := users.ActivateInvitation(ctx, "blocked", "invalid"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("suspended account activated: %v", err)
	}
	exec("UPDATE subscriptions SET plan_code='family' WHERE tenant_id=$1", testTenantB)
	existing, err := users.CreateInvitation(ctx, operator, testTenantB, email, "No cambiar", "guardian", testDigest("existing"), time.Now().Add(time.Hour))
	if err != nil || existing.RequiresActivation || existing.User.ID != userID || existing.User.DisplayName != "Prueba" {
		t.Fatalf("assigning an activated user changed the account: %v", err)
	}
	user, err := users.FindUserByEmail(ctx, email)
	if err != nil || user.DisplayName != "Prueba" {
		t.Fatalf("changed activated display name: %v", err)
	}
}

func TestInvitationActivationOrWithdrawalPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	op := identity.User{ID: testUserID}
	_, err := pool.Exec(ctx, `INSERT INTO users(id,email,display_name,platform_role)
		VALUES ($1,'operator@example.invalid','Operator','platform_admin')`, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := users.CreateTenant(ctx, op, "Prueba", "prueba")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		email := fmt.Sprintf("test-%d@example.invalid", i)
		token := fmt.Sprintf("activation-%d", i)
		digest := sha256.Sum256([]byte(token))
		invitation, err := users.CreateInvitation(ctx, op, tenant.ID, email, "Prueba", "guardian", digest[:], time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		var id string
		if err := pool.QueryRow(ctx, "SELECT id::text FROM user_invitations WHERE user_id=$1", invitation.User.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		var accepted, revoked error
		var group sync.WaitGroup
		group.Go(func() { accepted = users.ActivateInvitation(ctx, token, "test-only") })
		group.Go(func() { revoked = users.RevokeInvitation(ctx, op, id) })
		group.Wait()
		if !((accepted == nil && errors.Is(revoked, identity.ErrNotFound)) ||
			(revoked == nil && errors.Is(accepted, identity.ErrNotFound))) {
			t.Fatalf("unexpected results: activation=%v revocation=%v", accepted, revoked)
		}
		var active, withdrawn, hasPassword, member bool
		var transitions int
		err = pool.QueryRow(ctx, `SELECT i.accepted_at IS NOT NULL, i.revoked_at IS NOT NULL,
			u.password_hash IS NOT NULL, m.status='active',
			(SELECT count(*) FROM audit_log WHERE (action='identity.invitation.accepted' AND resource_id=u.id)
			 OR (action='platform.invitation.revoked' AND resource_id=i.id))
			FROM user_invitations i JOIN users u ON u.id=i.user_id
			JOIN tenant_users m ON m.user_id=u.id AND m.tenant_id=i.tenant_id
			WHERE i.id=$1`, id).Scan(&active, &withdrawn, &hasPassword, &member, &transitions)
		if err != nil || active != (accepted == nil) || withdrawn == active || hasPassword != active || member != active || transitions != 1 {
			t.Fatalf("inconsistent state: accepted=%t revoked=%t password=%t member=%t transitions=%d err=%v", active, withdrawn, hasPassword, member, transitions, err)
		}
	}
}

func TestConcurrentLastSeatPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	operator := identity.User{ID: testUserID}
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,display_name,platform_role)
		VALUES ($1,'op@example.invalid','Operator','platform_admin')`, operator.ID); err != nil {
		t.Fatal(err)
	}
	tenant, err := users.CreateTenant(ctx, operator, "Cupo", "cupo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE subscriptions SET plan_code='basic' WHERE tenant_id=$1`, tenant.ID); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	results := make(chan error, 8)
	for i := range cap(results) {
		group.Go(func() {
			email := fmt.Sprintf("test-%d@example.invalid", i)
			digest := sha256.Sum256([]byte(email))
			_, err := users.CreateInvitation(ctx, operator, tenant.ID, email, "Propietario",
				"tenant_owner", digest[:], time.Now().Add(time.Hour))
			results <- err
		})
	}
	group.Wait()
	close(results)
	var accepted int
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, subscription.ErrUserLimit) {
			t.Fatal(err)
		}
	}
	var members, invitations, audits, accounts int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM tenant_users),
		(SELECT count(*) FROM user_invitations), (SELECT count(*) FROM audit_log WHERE action='platform.user.invited'),
		(SELECT count(*) FROM users WHERE status='invited')`).Scan(&members, &invitations, &audits, &accounts)
	if err != nil || accepted != 1 || members != 1 || invitations != 1 || audits != 1 || accounts != 1 {
		t.Fatalf("last seat: accepted %d, rows %d/%d/%d/%d: %v", accepted, members, invitations, audits, accounts, err)
	}
}
