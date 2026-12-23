package httpapi

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
)

const (
	testTenantA    = "00000000-0000-4000-8000-00000000000a"
	testTenantB    = "00000000-0000-4000-8000-00000000000b"
	testFamilyID   = "00000000-0000-4000-8000-00000000000c"
	testUserID     = "00000000-0000-4000-8000-00000000000d"
	testTenantPath = "/api/v1/tenants/"
	familyCSRF     = "synthetic-csrf"
)

func familyRequest(h http.Handler, token, method, path, body, csrf, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "apu_session", Value: token})
	r.Header.Set("Origin", "http://localhost:3001")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", csrf)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type recordingFamilyStore struct {
	familyStore
	actors []family.Actor
}

func (s *recordingFamilyStore) List(_ context.Context, actor family.Actor) ([]family.Family, error) {
	s.actors = append(s.actors, actor)
	return []family.Family{}, nil
}

func TestFamilyRoutesUseSelectedMembership(t *testing.T) {
	hash := sha256.Sum256([]byte(familyCSRF))
	auth := &stubIdentityStore{session: identity.Session{
		User: identity.User{ID: testUserID, Status: "active"},
		Memberships: []identity.Membership{
			{TenantID: testTenantA, Role: "tenant_owner"},
			{TenantID: testTenantB, Role: "guardian"},
		},
		MFAVerified: true, CSRFHash: hash[:],
	}}
	store := &recordingFamilyStore{}
	handler := testHandlerWithFamilies(t, auth, store)
	const a = testTenantPath + testTenantA + "/families"
	const b = testTenantPath + testTenantB + "/families"
	const link = "/" + testFamilyID + "/guardians/" + testUserID
	const body = `{"name":"Familia de prueba"}`
	for _, tc := range []struct {
		method, path, body, csrf, key string
		want                          int
	}{
		{"GET", b, "", "", "", 200},
		{"GET", testTenantPath + testTenantB + "/guardians", "", "", "", 403},
		{"GET", b + "/" + testFamilyID + "/guardians", "", "", "", 403},
		{"POST", b, body, familyCSRF, "", 403},
		{"PATCH", b + "/" + testFamilyID, body, familyCSRF, "", 403},
		{"PUT", b + link, "", familyCSRF, "", 403},
		{"DELETE", b + link, "", familyCSRF, "", 403},
		{"POST", a, body, "", "", 403},
		{"PATCH", a + "/" + testFamilyID, body, "wrong", "", 403},
		{"PUT", a + link, "", "wrong", "", 403},
		{"DELETE", a + link, "", "", "", 403},
		{"GET", testTenantPath + "invalid/families", "", "", "", 400},
		{"GET", a + "/invalid", "", "", "", 400},
		{"PUT", a + link + "bad", "", familyCSRF, "", 400},
		{"PUT", a + link, body, familyCSRF, "", 400},
		{"POST", a, `{"name":"x","tenantId":"forged"}`, familyCSRF, "", 400},
		{"POST", a, `{"name":" "}`, familyCSRF, "", 400},
		{"POST", a, body + body, familyCSRF, "", 400},
		{"POST", a, body, familyCSRF, "short", 400},
	} {
		w := familyRequest(handler, "valid-session", tc.method, tc.path, tc.body, tc.csrf, tc.key)
		if w.Code != tc.want {
			t.Errorf("%s %s: want %d, got %d %s", tc.method, tc.path, tc.want, w.Code, w.Body)
		}
	}

	for _, role := range []string{"platform_admin", "support_agent"} {
		auth.session.User.PlatformRole = &role
		if w := familyRequest(handler, "valid-session", "GET", a, "", "", ""); w.Code != 403 {
			t.Errorf("%s must not access families: %d", role, w.Code)
		}
	}
	auth.session.User.PlatformRole = nil
	auth.session.MFAVerified = false
	if w := familyRequest(handler, "valid-session", "GET", a, "", "", ""); w.Code != 401 {
		t.Errorf("expected MFA challenge, got %d", w.Code)
	}
	if len(store.actors) != 1 || store.actors[0] != (family.Actor{UserID: testUserID, TenantID: testTenantB, Role: "guardian"}) {
		t.Fatalf("unexpected store calls: %+v", store.actors)
	}

	preflight := familyRequest(handler, "", "OPTIONS", a+link, "", "", "")
	if preflight.Code != 204 || !strings.Contains(preflight.Header().Get("Access-Control-Allow-Methods"), "PUT, DELETE") ||
		!strings.Contains(preflight.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key") {
		t.Error("missing CORS support for family operations")
	}
}
