package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
)

func TestSubscriptionPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users := identity.NewStore(pool)
	plans := subscription.NewStore(pool, 72*time.Hour, true)
	families := family.NewStore(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := password.Hash("subscription-test-pass")
	if err != nil {
		t.Fatal(err)
	}
	login := func(token string, platform bool) identity.User {
		t.Helper()
		var user identity.User
		var role *string
		if platform {
			r := "platform_admin"
			role = &r
		}
		err := pool.QueryRow(ctx, `INSERT INTO users(email,display_name,password_hash,platform_role)
            VALUES ($1,$2,$3,$4) RETURNING id::text`, token+"@example.invalid", token, hash, role).Scan(&user.ID)
		if err != nil {
			t.Fatal(err)
		}
		seedSession(t, pool, user.ID, token, true)
		return user
	}
	operator := login("operator", true)
	owner := login("owner", false)
	admin := login("admin", false)
	guardian := login("guardian", false)
	tenant, err := users.CreateTenant(ctx, operator, "Primera", "first")
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.CreateTenant(ctx, operator, "Segunda", "second")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO tenant_users (tenant_id,user_id,role) VALUES
        ($1,$2,'tenant_owner'),($1,$3,'tenant_admin'),($1,$4,'guardian'),($5,$2,'guardian')`,
		tenant.ID, owner.ID, admin.ID, guardian.ID, other.ID)

	directory, err := users.PlatformUsers(ctx)
	if err != nil || len(directory) != 4 {
		t.Fatalf("platform directory: %v, %d rows", err, len(directory))
	}
	for _, user := range directory {
		if user.ActiveSessions != 1 || user.Memberships == nil {
			t.Fatalf("invalid platform user counts: %+v", user)
		}
		if user.ID == operator.ID && len(user.Memberships) != 0 {
			t.Fatal("unexpected operator memberships")
		}
		if user.ID == owner.ID && (len(user.Memberships) != 2 ||
			user.Memberships[0].TenantID != tenant.ID || user.Memberships[0].Role != "tenant_owner" ||
			user.Memberships[1].TenantName != "Segunda" || user.Memberships[1].Role != "guardian") {
			t.Fatalf("unexpected owner memberships: %+v", user.Memberships)
		}
	}

	server, err := New(users, families, plans, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{Attempts: testAttempts(t, pool), AllowedOrigin: "http://localhost:3001"})
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler(http.NotFound, http.NotFound)
	platform := "/api/v1/platform/tenants/" + tenant.ID + "/subscription"
	account := testTenantPath + tenant.ID + "/subscription"
	familyPath := testTenantPath + tenant.ID + "/families"
	check := func(token, method, path, body string, status int) string {
		t.Helper()
		w := familyRequest(h, token, method, path, body, familyCSRF, "")
		if w.Code != status {
			t.Fatalf("%s %s %s: want %d, got %d %s", token, method, path, status, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "subscription-test-pass") {
			t.Fatal("password leaked")
		}
		return w.Body.String()
	}
	read := func(raw string) subscription.Snapshot {
		t.Helper()
		var s subscription.Snapshot
		if err := json.Unmarshal([]byte(raw), &s); err != nil || s.TenantID != tenant.ID {
			t.Fatalf("unexpected response: %s", raw)
		}
		return s
	}
	const pass = `"currentPassword":"subscription-test-pass"`
	const cancel = `{"version":5,` + pass + `}`
	const pause = `{"version":1,"action":"pause",` + pass + `}`
	// Every operator action that grants access or invalidates credentials
	// requires confirmation even when the session has already completed MFA.
	const root = "/api/v1/platform"
	for _, endpoint := range []struct{ method, path, fields string }{
		{"PATCH", root + "/tenants/" + tenant.ID + "/status", `"status":"suspended"`},
		{"PATCH", root + "/users/" + guardian.ID + "/status", `"status":"suspended"`},
		{"PATCH", root + "/tenants/" + tenant.ID + "/users/" + guardian.ID, `"role":"tenant_admin"`},
		{"POST", root + "/users/" + guardian.ID + "/sessions/revoke", ""},
		{"POST", root + "/invitations", fmt.Sprintf(`"tenantId":"%s","role":"guardian","displayName":"Nuevo","email":"new@example.invalid"`, tenant.ID)},
	} {
		check("operator", endpoint.method, endpoint.path, "{"+endpoint.fields+"}", 400)
		fields := endpoint.fields
		if fields != "" {
			fields += ","
		}
		check("operator", endpoint.method, endpoint.path, "{"+fields+`"currentPassword":"incorrect"}`, 401)
	}
	check("guardian", "GET", familyPath, "", 200)
	for _, tc := range []struct {
		token, method, path, body string
		status                    int
	}{
		{"unknown", "GET", account, "", 401},
		{"operator", "GET", account, "", 403},
		{"guardian", "GET", account, "", 403},
		{"owner", "GET", testTenantPath + other.ID + "/subscription", "", 403},
		{"owner", "GET", platform, "", 403},
		{"admin", "POST", account + "/cancel", cancel, 403},
		{"owner", "POST", platform + "/simulate", "{}", 403},
		{"operator", "PATCH", platform, `{"action":"active","version":1,` + pass + `}`, 400},
		{"operator", "PATCH", platform, `{"action":"pause","version":1,"currentPassword":"incorrect"}`, 401},
		{"operator", "POST", platform + "/simulate", `{"card":"forbidden"}`, 400},
		{"operator", "PATCH", platform, `{"action":"change_plan","planCode":"basic","version":1,` + pass + `}`, 409},
	} {
		check(tc.token, tc.method, tc.path, tc.body, tc.status)
	}
	if w := familyRequest(h, "operator", "PATCH", platform, pause, "", ""); w.Code != 403 {
		t.Fatalf("CSRF bypass: %d", w.Code)
	}
	s := read(check("operator", "GET", platform, "", 200))
	if s.Version != 1 || s.Status != "trial" || !s.SimulationEnabled || s.CanCancel || s.Plan.Code != "family" ||
		len(s.Plans) != 3 || s.Usage.Users != 3 || s.PeriodEnd.Sub(s.PeriodStart) != 336*time.Hour {
		t.Fatalf("initial %+v", s)
	}
	if a := read(check("admin", "GET", account, "", 200)); a.SimulationEnabled || a.CanCancel {
		t.Fatal("admin can manage billing")
	}
	if !read(check("owner", "GET", account, "", 200)).CanCancel {
		t.Fatal("owner cannot cancel")
	}

	var f family.Family
	if err := json.Unmarshal([]byte(check("admin", "POST", familyPath, `{"name":"Uno"}`, 201)), &f); err != nil {
		t.Fatal(err)
	}
	link := familyPath + "/" + f.ID + "/guardians/" + guardian.ID
	check("owner", "PUT", link, "", 204)
	if paused := read(check("operator", "PATCH", platform, pause, 200)); paused.Access != "blocked" || !paused.Paused {
		t.Fatal("pause failed")
	}
	check("operator", "PATCH", platform, pause, 409)
	check("guardian", "GET", familyPath, "", 403)
	check("admin", "PATCH", familyPath+"/"+f.ID, `{"name":"Dos"}`, 403)
	check("admin", "POST", familyPath, `{"name":"Dos"}`, 403)
	check("admin", "DELETE", link, "", 204)
	check("admin", "PUT", link, "", 403)
	check("operator", "PATCH", platform, `{"action":"resume","version":2,`+pass+`}`, 200)

	const approved = `{"version":3,"eventId":"12345678-1234-4000-8000-123456789012","outcome":"approved","currency":"USD","amountMinor":100,` + pass + `}`
	sim := platform + "/simulate"
	exec("ALTER TABLE audit_log ADD CONSTRAINT reject_plan CHECK (resource_type <> 'subscription') NOT VALID")
	check("operator", "POST", sim, approved, 500)
	exec("ALTER TABLE audit_log DROP CONSTRAINT reject_plan")
	paid := read(check("operator", "POST", sim, approved, 200))
	retry := read(check("operator", "POST", sim, approved, 200))
	if paid.Version != 4 || paid.Status != "active" || paid.Version != retry.Version || !paid.PeriodEnd.Equal(retry.PeriodEnd) {
		t.Fatal("duplicate renewal")
	}
	check("operator", "POST", sim, strings.Replace(approved, "USD", "EUR", 1), 409)
	failed := `{"version":4,"eventId":"12345678-1234-4000-8000-123456789013","outcome":"failed","currency":"USD","amountMinor":100,` + pass + `}`
	due := read(check("operator", "POST", sim, failed, 200))
	if got := due.RecentSimulations; len(got) != 2 || got[0].Outcome != "failed" || got[1].Outcome != "approved" ||
		got[0].AmountMinor != 100 || got[0].Currency != "USD" || got[0].CreatedAt.IsZero() ||
		got[1].EventID != "12345678-1234-4000-8000-123456789012" {
		t.Fatalf("payment attempts out of order, duplicated or missing: %+v", got)
	}
	for _, token := range []string{"owner", "admin"} {
		if strings.Contains(check(token, "GET", account, "", 200), "recentSimulations") {
			t.Fatal("simulation history was disclosed to tenant")
		}
	}
	if strings.Contains(check("operator", "GET", root+"/tenants/"+other.ID+"/subscription", "", 200), "recentSimulations") {
		t.Fatal("simulation history crossed tenants")
	}
	off := subscription.NewStore(pool, time.Hour, false)
	hidden, err := off.Get(ctx, subscription.Actor{TenantID: tenant.ID, UserID: operator.ID, Role: "platform_admin"})
	if err != nil || hidden.SimulationEnabled || len(hidden.RecentSimulations) != 0 {
		t.Fatalf("disabled history visible: %v", err)
	}
	if due.Status != "past_due" || due.GraceUntil == nil || due.GraceUntil.Sub(due.PeriodEnd) != 72*time.Hour || due.Access != "full" {
		t.Fatal("incorrect grace")
	}
	cancelled := read(check("owner", "POST", account+"/cancel", cancel, 200))
	if cancelled.Status != "cancelled" || cancelled.CanCancel || cancelled.Access != "full" || !cancelled.PeriodEnd.Equal(paid.PeriodEnd) {
		t.Fatal("lost paid time")
	}
	if replay := read(check("operator", "POST", sim, approved, 200)); replay.Status != "cancelled" {
		t.Fatal("replayed old state")
	}
	exec("UPDATE subscriptions SET period_start=now()-interval '2 days',period_end=now()-interval '1 day' WHERE tenant_id=$1", tenant.ID)
	if final := read(check("owner", "GET", account, "", 200)); final.Status != "terminated" || final.Access != "blocked" {
		t.Fatal("cancellation did not expire")
	}
	var events, payments int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_log WHERE resource_type='subscription'),
        (SELECT count(*) FROM simulated_payments)`).Scan(&events, &payments); err != nil || events != 5 || payments != 2 {
		t.Fatalf("audit %d payments %d: %v", events, payments, err)
	}

	actor := subscription.Actor{TenantID: other.ID, UserID: operator.ID, Role: "platform_admin"}
	disabled := subscription.NewStore(pool, time.Hour, false)
	if _, err := disabled.Simulate(ctx, actor, subscription.Payment{}); !errors.Is(err, subscription.ErrNotFound) {
		t.Fatalf("simulator enabled: %v", err)
	}
	exec("UPDATE tenant_users SET role='tenant_owner' WHERE tenant_id=$1 AND user_id=$2", other.ID, owner.ID)
	if _, err := plans.Change(ctx, actor, subscription.Change{Version: 1, Action: "change_plan", PlanCode: "basic"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	member := family.Actor{TenantID: other.ID, UserID: owner.ID, Role: "tenant_owner"}
	for i := range cap(results) {
		wg.Go(func() {
			_, _, err := families.Create(ctx, member, fmt.Sprintf("Family %d", i), fmt.Sprintf("unique-key-%d", i))
			results <- err
		})
	}
	wg.Wait()
	close(results)
	var won int
	for err := range results {
		if err == nil {
			won++
		} else if !errors.Is(err, subscription.ErrFamilyLimit) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d simultaneous creations succeeded", won)
	}
	var name string
	if err := pool.QueryRow(ctx, "SELECT name FROM families WHERE tenant_id=$1", other.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if _, created, err := families.Create(ctx, member, name, "unique-key-"+strings.TrimPrefix(name, "Family ")); err != nil || created {
		t.Fatalf("replay at capacity: %v", err)
	}
	body := fmt.Sprintf(`{"tenantId":"%s","email":"new@example.invalid","displayName":"Nuevo","role":"guardian","currentPassword":"subscription-test-pass"}`, other.ID)
	if raw := check("operator", "POST", "/api/v1/platform/invitations", body, 409); !strings.Contains(raw, "user_limit_reached") {
		t.Fatal(raw)
	}
	exec("UPDATE subscriptions SET plan_code='family' WHERE tenant_id=$1", other.ID)
	var issued struct {
		Token string `json:"activationToken"`
	}
	if err := json.Unmarshal([]byte(check("operator", "POST", root+"/invitations", body, 201)), &issued); err != nil || issued.Token == "" {
		t.Fatal("missing invitation token")
	}
	visible := check("operator", "GET", root+"/users", "", 200)
	if strings.Contains(visible, issued.Token) || strings.Contains(visible, "tokenHash") {
		t.Fatal("directory exposed invitation credentials")
	}
	var directoryResult struct {
		Items []identity.PlatformUser `json:"items"`
	}
	if err := json.Unmarshal([]byte(visible), &directoryResult); err != nil {
		t.Fatal(err)
	}
	var pending *identity.PendingInvitation
	for _, entry := range directoryResult.Items {
		if entry.Email == "new@example.invalid" {
			pending = entry.PendingInvitation
		}
	}
	if pending == nil || pending.ID == "" || pending.TenantID != other.ID || pending.TenantName != other.Name ||
		pending.Role != "guardian" || !pending.ExpiresAt.After(time.Now()) {
		t.Fatalf("unexpected invitation: %+v", pending)
	}
	revoke := root + "/invitations/" + pending.ID + "/revoke"
	const auth = "{" + pass + "}"
	check("owner", "POST", revoke, auth, 403)
	if w := familyRequest(h, "operator", "POST", revoke, auth, "", ""); w.Code != 403 {
		t.Fatalf("invitation withdrawal without CSRF: %d", w.Code)
	}
	check("operator", "POST", root+"/invitations/not-an-id/revoke", auth, 400)
	check("operator", "POST", revoke, `{"currentPassword":"invalid"}`, 401)
	exec("UPDATE subscriptions SET paused=true WHERE tenant_id=$1", other.ID)
	check("operator", "POST", revoke, auth, 204)
	check("operator", "POST", revoke, auth, 404)
	if strings.Contains(check("operator", "GET", root+"/users", "", 200), "pendingInvitation") {
		t.Fatal("revoked invitation is still visible")
	}
	exec("UPDATE subscriptions SET paused=false WHERE tenant_id=$1", other.ID)
	if err := users.ActivateInvitation(ctx, issued.Token, "invalid"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("revoked invitation activated: %v", err)
	}
	var withdrawals int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='platform.invitation.revoked'
		AND actor_user_id=$1 AND tenant_id=$2 AND resource_id=$3`, operator.ID, other.ID, pending.ID).Scan(&withdrawals); err != nil || withdrawals != 1 {
		t.Fatalf("withdrawal audit: %d, %v", withdrawals, err)
	}
}

func TestSimulatedFirstPaymentAndGracePostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	plans := subscription.NewStore(pool, 72*time.Hour, true)
	families := family.NewStore(pool)
	operator := subscription.Actor{TenantID: testTenantA, UserID: testUserID, Role: "platform_admin"}
	owner := family.Actor{TenantID: testTenantA, UserID: testFamilyID, Role: "tenant_owner"}
	tutor := family.Actor{TenantID: testTenantA, UserID: testTenantB, Role: "guardian"}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Grace','grace')`, testTenantA)
	exec(`INSERT INTO subscriptions(tenant_id) VALUES ($1)`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name,platform_role) VALUES
		($1,'op@example.invalid','Operator','platform_admin'),
		($2,'own@example.invalid','Owner',NULL),($3,'tutor@example.invalid','Tutor',NULL)`,
		operator.UserID, owner.UserID, tutor.UserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES
		($1,$2,'tenant_owner'),($1,$3,'guardian')`, testTenantA, owner.UserID, tutor.UserID)
	f, _, err := families.Create(ctx, owner, "Familia", "initial-family-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := families.SetGuardian(ctx, owner, f.ID, tutor.UserID, true); err != nil {
		t.Fatal(err)
	}
	simulate := func(version int64, outcome string) subscription.Snapshot {
		t.Helper()
		payment := subscription.Payment{
			EventID: fmt.Sprintf("12345678-1234-4000-8000-%012d", version),
			Version: version, Outcome: outcome, AmountMinor: 100, Currency: "BOB",
		}
		result, err := plans.Simulate(ctx, operator, payment)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	simulate(1, "failed")
	paid := simulate(2, "approved")
	days := paid.PeriodEnd.Sub(paid.PeriodStart) / (24 * time.Hour)
	if days < 28 || days > 31 || !paid.PeriodStart.Equal(paid.UpdatedAt) {
		t.Fatalf("unexpected first paid period: %+v", paid)
	}
	simulate(3, "failed")
	renewed := simulate(4, "approved")
	if !renewed.PeriodStart.Equal(paid.PeriodStart) || renewed.PeriodEnd.Sub(paid.PeriodEnd) < 28*24*time.Hour {
		t.Fatal("renewal lost previously paid time")
	}
	simulate(5, "failed")
	exec(`UPDATE subscriptions SET period_start=now()-interval '31 days',
		period_end=now()-interval '1 day', grace_until=now()+interval '2 days'`)
	if _, err := families.Get(ctx, tutor, f.ID); err != nil {
		t.Fatalf("guardian cannot read during grace: %v", err)
	}
	if _, _, err := families.Create(ctx, owner, "Nueva", "during-grace-key"); !errors.Is(err, subscription.ErrInactive) {
		t.Fatalf("write during grace: %v", err)
	}
	exec(`UPDATE subscriptions SET grace_until=now()-interval '1 minute'`)
	if _, err := families.Get(ctx, tutor, f.ID); !errors.Is(err, subscription.ErrInactive) {
		t.Fatalf("guardian read after grace: %v", err)
	}
	if err := families.SetGuardian(ctx, owner, f.ID, tutor.UserID, false); err != nil {
		t.Fatalf("guardian removal after grace: %v", err)
	}
	recovered := simulate(6, "approved")
	if recovered.Access != "full" || recovered.GraceUntil != nil || !recovered.PeriodStart.Equal(recovered.UpdatedAt) {
		t.Fatalf("did not recover from expiration: %+v", recovered)
	}
	for version := int64(7); version <= 12; version++ {
		simulate(version, "approved")
	}
	// An earlier test may have started first and committed later.
	exec("UPDATE simulated_payments SET created_at=now()-interval '1 day' WHERE expected_version=12")
	latest, err := plans.Get(ctx, operator)
	if err != nil || len(latest.RecentSimulations) != 10 {
		t.Fatalf("expected ten recent simulations, got %d: %v", len(latest.RecentSimulations), err)
	}
	for i, record := range latest.RecentSimulations {
		if record.EventID != fmt.Sprintf("12345678-1234-4000-8000-%012d", 12-i) {
			t.Fatalf("unexpected event in position %d", i)
		}
	}
}
