package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/database"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only the randomly named database created here is migrated and removed.
func familyTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("APU_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set APU_TEST_DATABASE_URL to run the PostgreSQL family tests")
	}
	base, err := url.Parse(dsn)
	if err != nil || (base.Scheme != "postgres" && base.Scheme != "postgresql") || base.Query().Has("dbname") {
		t.Fatal("expected a PostgreSQL URL with the database in the path")
	}
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	name := "apu_family_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(t.Context(), "CREATE DATABASE "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(context.Background(), "DROP DATABASE "+quoted); err != nil {
			t.Errorf("remove temporary database: %v", err)
		}
	})
	base.Path = "/" + name
	cfg, err := database.ParseConfig(base.String(), "test")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := database.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Family and commercial fixtures start with an existing session. MFA enrollment
// and login are exercised separately using actual challenges.
func seedSession(t *testing.T, pool *pgxpool.Pool, userID, token string, verified bool) {
	t.Helper()
	tokenHash, csrfHash := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(familyCSRF))
	_, err := pool.Exec(t.Context(), `INSERT INTO sessions(user_id,token_hash,csrf_hash,expires_at,mfa_verified_at)
       VALUES ($1,$2,$3,$4,CASE WHEN $5 THEN now() ELSE NULL END)`, userID, tokenHash[:], csrfHash[:], time.Now().Add(time.Hour), verified)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFamilyPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name) VALUES ($1, 'test-a', 'A'), ($2, 'test-b', 'B')`, testTenantA, testTenantB)
	exec("INSERT INTO subscriptions (tenant_id) SELECT id FROM tenants")
	users := identity.NewStore(pool)
	families := family.NewStore(pool)
	h := testHandlerWithFamilies(t, users, families)
	addMember := func(tenant, token, role string) string {
		t.Helper()
		var user identity.User
		err := pool.QueryRow(ctx, `
			INSERT INTO users (email, display_name) VALUES ($1, $2) RETURNING id::text
		`, token+"@example.invalid", token).Scan(&user.ID)
		if err != nil {
			t.Fatal(err)
		}
		exec("INSERT INTO tenant_users (tenant_id, user_id, role) VALUES ($1, $2, $3)", tenant, user.ID, role)
		seedSession(t, pool, user.ID, token, role != "guardian")
		return user.ID
	}

	owner := addMember(testTenantA, "owner", "tenant_owner")
	admin := addMember(testTenantA, "admin", "tenant_admin")
	tutor := addMember(testTenantA, "tutor", "guardian")
	second := addMember(testTenantA, "second", "guardian")
	addMember(testTenantB, "other-admin", "tenant_admin")
	other := addMember(testTenantB, "other", "guardian")

	const a = testTenantPath + testTenantA
	const b = testTenantPath + testTenantB
	const body = `{"name":"  Familia Ñ  "}`
	const renamed = `{"name":"Nueva"}`
	const key = "create-family-01"
	check := func(token, method, path, data, retryKey string, status int) string {
		t.Helper()
		w := familyRequest(h, token, method, path, data, familyCSRF, retryKey)
		if w.Code != status {
			t.Fatalf("%s %s %s: want %d, got %d %s", token, method, path, status, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "@example.invalid") || strings.Contains(w.Body.String(), "create_key") {
			t.Fatal("private data in family response")
		}
		return w.Body.String()
	}
	readFamily := func(data string) family.Family {
		t.Helper()
		var result family.Family
		if err := json.Unmarshal([]byte(data), &result); err != nil || result.ID == "" {
			t.Fatalf("invalid family: %s", data)
		}
		return result
	}
	f := readFamily(check("owner", "POST", a+"/families", body, key, 201))
	if f.Name != "Familia Ñ" || f.TenantID != testTenantA || f.CreatedAt.IsZero() {
		t.Fatalf("unexpected family %+v", f)
	}
	path := a + "/families/" + f.ID
	link := path + "/guardians/" + tutor
	otherFamily := readFamily(check("other-admin", "POST", b+"/families", body, key, 201))
	secondFamily := readFamily(check("admin", "POST", a+"/families", renamed, "", 201))
	if got := check("admin", "GET", a+"/families", "", "", 200); !strings.Contains(got, f.ID) ||
		!strings.Contains(got, secondFamily.ID) || strings.Contains(got, otherFamily.ID) {
		t.Fatalf("incorrect tenant listing: %s", got)
	}

	for _, tc := range []struct{ method, suffix, data string }{
		{"GET", "/families", ""},
		{"GET", "/guardians", ""},
		{"POST", "/families", body},
		{"GET", "/families/" + otherFamily.ID, ""},
		{"PATCH", "/families/" + otherFamily.ID, renamed},
		{"GET", "/families/" + otherFamily.ID + "/guardians", ""},
		{"PUT", "/families/" + otherFamily.ID + "/guardians/" + other, ""},
		{"DELETE", "/families/" + otherFamily.ID + "/guardians/" + other, ""},
	} {
		check("owner", tc.method, b+tc.suffix, tc.data, "", 403)
		if strings.Contains(tc.suffix, otherFamily.ID) {
			check("owner", tc.method, a+tc.suffix, tc.data, "", 404)
		}
	}
	for _, id := range []string{other, admin, owner, testUserID} {
		check("admin", "PUT", path+"/guardians/"+id, "", "", 404)
	}
	if got := check("tutor", "GET", a+"/families", "", "", 200); strings.TrimSpace(got) != `{"items":[]}` {
		t.Fatalf("expected empty list: %s", got)
	}
	check("tutor", "GET", path, "", "", 404)
	check("admin", "PUT", link, "", "", 204)
	check("admin", "PUT", link, "", "", 204)
	check("tutor", "GET", path, "", "", 200)
	if got := check("tutor", "GET", a+"/families", "", "", 200); !strings.Contains(got, f.ID) || strings.Contains(got, secondFamily.ID) {
		t.Fatalf("incorrect guardian listing: %s", got)
	}
	check("second", "GET", path, "", "", 404)
	check("tutor", "GET", a+"/families/"+secondFamily.ID, "", "", 404)
	check("tutor", "PATCH", path, renamed, "", 403)
	check("tutor", "DELETE", link, "", "", 403)
	if got := check("owner", "GET", path+"/guardians", "", "", 200); !strings.Contains(got, tutor) || strings.Contains(got, second) {
		t.Fatalf("unexpected guardian list: %s", got)
	}

	updated := readFamily(check("admin", "PATCH", path, renamed, "", 200))
	if updated.Name != "Nueva" || updated.ID != f.ID || !updated.UpdatedAt.After(f.UpdatedAt) {
		t.Fatalf("unexpected rename: %+v", updated)
	}
	check("admin", "PATCH", path, renamed, "", 200)
	if replay := readFamily(check("owner", "POST", a+"/families", body, key, 200)); replay != updated {
		t.Fatalf("retry changed family: %+v", replay)
	}
	check("owner", "POST", a+"/families", renamed, key, 409)

	exec("UPDATE tenant_users SET status = 'suspended' WHERE user_id = $1", tutor)
	check("tutor", "GET", path, "", "", 403)
	check("admin", "PUT", link, "", "", 404)
	if got := check("admin", "GET", a+"/guardians", "", "", 200); !strings.Contains(got, second) ||
		strings.Contains(got, tutor) || strings.Contains(got, other) || strings.Contains(got, owner) {
		t.Fatalf("incorrect assignable guardians: %s", got)
	}
	if got := check("admin", "GET", path+"/guardians", "", "", 200); !strings.Contains(got, `"active":false`) {
		t.Fatalf("expected inactive link: %s", got)
	}
	check("owner", "DELETE", link, "", "", 204)
	check("owner", "DELETE", link, "", "", 204)
	exec("UPDATE tenant_users SET status = 'active' WHERE user_id = $1", tutor)
	check("tutor", "GET", path, "", "", 404)

	var events, distinctActions int
	err := pool.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT action) FROM audit_log
		WHERE resource_type = 'family' AND resource_id = $1 AND tenant_id = $2
	`, f.ID, testTenantA).Scan(&events, &distinctActions)
	if err != nil || events != 4 || distinctActions != 4 {
		t.Fatalf("unexpected family audit: %d events, %d actions, %v", events, distinctActions, err)
	}
	platformEvents, err := users.PlatformAudit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range platformEvents {
		if event.ResourceType == "family" {
			t.Fatal("family audit exposed to platform")
		}
	}

	_, err = pool.Exec(ctx, "INSERT INTO family_guardians (tenant_id,family_id,user_id) VALUES ($1,$2,$3)", testTenantA, f.ID, other)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("expected tenant foreign key rejection, got %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO family_guardians (tenant_id,family_id,user_id) VALUES ($1,$2,$3)", testTenantA, otherFamily.ID, tutor)
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("expected family foreign key rejection, got %v", err)
	}
	exec("ALTER TABLE audit_log ADD CONSTRAINT reject_family_audit CHECK (resource_type <> 'family') NOT VALID")
	check("owner", "PUT", link, "", "", 500)
	check("tutor", "GET", path, "", "", 404)
	exec("ALTER TABLE audit_log DROP CONSTRAINT reject_family_audit")

	// A live session loses only the revoked family. The other guardian keeps access.
	secondPath := a + "/families/" + secondFamily.ID
	check("owner", "PUT", link, "", "", 204)
	check("admin", "PUT", path+"/guardians/"+second, "", "", 204)
	check("admin", "PUT", secondPath+"/guardians/"+tutor, "", "", 204)
	check("tutor", "GET", path, "", "", 200)
	check("admin", "DELETE", link, "", "", 204)
	check("tutor", "GET", path, "", "", 404)
	check("second", "GET", path, "", "", 200)
	check("tutor", "GET", secondPath, "", "", 200)

	actor := family.Actor{UserID: owner, TenantID: testTenantA, Role: "tenant_owner"}
	testConcurrentCreation(t, families, actor)
	exec("UPDATE tenant_users SET role = 'guardian' WHERE user_id = $1", owner)
	if _, _, err := families.Create(ctx, actor, "stale", ""); !errors.Is(err, family.ErrForbidden) {
		t.Fatalf("stale role accepted: %v", err)
	}
	check("owner", "GET", path, "", "", 404)
	exec("UPDATE tenants SET status = 'suspended' WHERE id = $1", testTenantA)
	check("admin", "GET", path, "", "", 403)
	exec("UPDATE sessions SET revoked_at = now() WHERE user_id = $1", admin)
	check("admin", "GET", path, "", "", 401)
}

func testConcurrentCreation(t *testing.T, store *family.Store, actor family.Actor) {
	t.Helper()
	var wg sync.WaitGroup
	ids := make(chan string, 4)
	for range cap(ids) {
		wg.Go(func() {
			f, _, err := store.Create(t.Context(), actor, "Concurrent", "concurrent-create")
			if err != nil {
				t.Error(err)
				return
			}
			ids <- f.ID
		})
	}
	wg.Wait()
	close(ids)
	first := <-ids
	for id := range ids {
		if id != first {
			t.Fatal("concurrent retries created multiple families")
		}
	}
}
