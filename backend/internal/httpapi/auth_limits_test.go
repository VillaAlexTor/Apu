package httpapi

import (
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
)

type authTestStore struct {
	*stubIdentityStore
	securityStore
	*stubPlatformStore
	lookups int
}

func (s *authTestStore) FindUserByEmail(ctx context.Context, email string) (identity.User, error) {
	s.lookups++
	return s.stubIdentityStore.FindUserByEmail(ctx, email)
}

func authTestServer(t *testing.T) (*Server, *authTestStore, http.Handler) {
	t.Helper()
	csrf := sha256.Sum256([]byte("csrf"))
	store := &authTestStore{stubIdentityStore: &stubIdentityStore{session: identity.Session{
		CSRFHash: csrf[:], User: identity.User{ID: "synthetic", Status: "active"},
	}}, stubPlatformStore: &stubPlatformStore{}}
	s, err := New(store, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{
		Attempts:      &memoryAttempts{},
		AllowedOrigin: "http://localhost:3001", SessionTTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	store.session.User.PasswordHash = s.dummyPasswordHash
	empty := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }
	return s, store, s.Handler(empty, empty)
}

func authPost(h http.Handler, path, body, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, strings.NewReader(body))
	r.RemoteAddr = remote
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", "csrf")
	r.AddCookie(&http.Cookie{Name: "apu_session", Value: "valid-session"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAccountAttemptWindows(t *testing.T) {
	s, store, h := authTestServer(t)
	const first, other = "192.0.2.1:1000", "192.0.2.2:1000"
	s.limiter = attemptLimiter{&memoryAttempts{}, "unit", 1, 15 * time.Minute}
	s.resetLimiter = attemptLimiter{&memoryAttempts{}, "unit", 1, 15 * time.Minute}
	if w := authPost(h, "login", `{"email":" User@example.invalid ","password":"test"}`, first); w.Code != 401 {
		t.Fatalf("first attempt: %d", w.Code)
	}
	w := authPost(h, "login", `{"email":"user@example.invalid","password":"test"}`, other)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" || store.lookups != 1 {
		t.Fatal("login account budget not enforced before lookup")
	}
	a := authPost(h, "password/reset/request", `{"email":"USER@example.invalid"}`, first)
	b := authPost(h, "password/reset/request", `{"email":" user@example.invalid "}`, other)
	if a.Code != 202 || b.Code != 202 || a.Body.String() != b.Body.String() || store.lookups != 2 {
		t.Fatal("recovery must be independent, limited per account and indistinguishable")
	}
	if strings.Contains(accountKey("user@example.invalid"), "user@example.invalid") {
		t.Fatal("plaintext email retained")
	}
}

func TestReauthenticationBudgetIsShared(t *testing.T) {
	s, _, h := authTestServer(t)
	s.limiter = attemptLimiter{&memoryAttempts{}, "unit", 1, 15 * time.Minute}
	const body = `{"currentPassword":"incorrect","newPassword":"new test value only"}`
	if w := authPost(h, "password/change", body, "192.0.2.1:1000"); w.Code != 401 {
		t.Fatalf("expected invalid current password, got %d", w.Code)
	}
	for path, payload := range map[string]string{
		"password/change": body, "session/renew": `{"currentPassword":"incorrect"}`,
	} {
		w := authPost(h, path, payload, "192.0.2.2:1000")
		if w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatalf("%s did not honor the shared budget", path)
		}
	}
}

func TestLinkLimitsAndPasswordCapacity(t *testing.T) {
	s, _, h := authTestServer(t)
	s.limiter = attemptLimiter{&memoryAttempts{}, "unit", 2, 15 * time.Minute}
	token, _, err := identity.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	for range cap(s.passwordSlots) {
		s.passwordSlots <- struct{}{}
	}
	for path, field := range map[string]string{"activate": "password", "password/reset/confirm": "newPassword"} {
		body := `{"token":"` + token + `","` + field + `":"test value for lab only"}`
		invalid := strings.Replace(body, token, strings.Repeat("!", len(token)), 1)
		for i, expected := range []int{400, 503, 429} {
			payload := body
			if i == 0 {
				payload = invalid
			}
			w := authPost(h, path, payload, "192.0.2.1:1000")
			if w.Code != expected || (i > 0 && w.Header().Get("Retry-After") == "") {
				t.Fatalf("%s status %d, want %d", path, w.Code, expected)
			}
		}
	}
	if w := authPost(h, "login", `{"email":"user@example.invalid","password":"test"}`, "192.0.2.1:1000"); w.Code != 503 {
		t.Fatalf("expected busy response, got %d", w.Code)
	}
	<-s.passwordSlots
	if _, err := s.hashPassword("short"); err == nil || len(s.passwordSlots) != cap(s.passwordSlots)-1 {
		t.Fatal("capacity was not released on password validation failure")
	}
}

func TestAmbiguousSessionInputs(t *testing.T) {
	_, store, h := authTestServer(t)
	for _, tc := range []struct {
		header, value string
		want          int
	}{
		{"Origin", "http://localhost:3001", 403},
		{"X-CSRF-Token", "csrf", 403},
		{"Cookie", "apu_session=other", 401},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		r.Header.Set("Origin", "http://localhost:3001")
		r.Header.Set("X-CSRF-Token", "csrf")
		r.AddCookie(&http.Cookie{Name: "apu_session", Value: "valid-session"})
		r.Header.Add(tc.header, tc.value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || store.revoked || w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Vary") != "Origin" {
			t.Fatalf("unexpected handling of duplicate %s: %d", tc.header, w.Code)
		}
	}
}
