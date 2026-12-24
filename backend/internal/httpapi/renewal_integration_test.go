package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
)

func TestSessionRenewalPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	secret, _, err := identity.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := password.Hash(secret)
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users(id,email,display_name,password_hash,platform_role) VALUES ($1,'renew@example.invalid','Operations',$2,'platform_admin')`, testUserID, hash)
	seedSession(t, pool, testUserID, "pending", false)
	seedSession(t, pool, testUserID, "old", true)
	store := identity.NewStore(pool)
	server, err := New(store, nil, nil, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)), Config{Attempts: testAttempts(t, pool), AllowedOrigin: "http://localhost:3001", SessionTTL: 2 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler(http.NotFound, http.NotFound)
	const url = "/api/v1/auth/session/renew"
	renew := func(token, csrf, value string, want int) map[string]string {
		t.Helper()
		input, _ := json.Marshal(map[string]string{"currentPassword": value})
		response := familyRequest(h, token, "POST", url, string(input), csrf, "")
		if response.Code != want {
			t.Fatalf("renew returned %d, want %d", response.Code, want)
		}
		if bytes.Contains(response.Body.Bytes(), []byte(secret)) {
			t.Fatal("disclosed credentials")
		}
		result := map[string]string{}
		for _, cookie := range response.Result().Cookies() {
			result[cookie.Name] = cookie.Value
		}
		if want == 200 && (!bytes.Contains(response.Body.Bytes(), []byte("expiresAt")) || response.Header().Get("Cache-Control") != "no-store") {
			t.Fatal("missing secure session response")
		}
		return result
	}
	renew("pending", familyCSRF, secret, 401)
	renew("old", "", secret, 403)
	renew("old", familyCSRF, "wrong", 401)
	exec(`ALTER TABLE audit_log ADD CONSTRAINT no_rotation CHECK (action<>'auth.session.renewed') NOT VALID`)
	if len(renew("old", familyCSRF, secret, 500)) != 0 {
		t.Fatal("issued cookies after rollback")
	}
	exec("ALTER TABLE audit_log DROP CONSTRAINT no_rotation")
	before, err := store.SessionByToken(ctx, "old")
	if err != nil {
		t.Fatal("failed audit invalidated previous session")
	}
	cookies := renew("old", familyCSRF, secret, 200)
	token, csrf := cookies["apu_session"], cookies["apu_csrf"]
	if token == "" || token == "old" || csrf == "" || csrf == familyCSRF {
		t.Fatal("missing rotation")
	}
	if len(renew("old", familyCSRF, secret, 401)) != 0 {
		t.Fatal("stale request cleared fresh cookies")
	}
	renew(token, familyCSRF, secret, 403)
	after, err := store.SessionByToken(ctx, token)
	if err != nil || before.ID != after.ID || !after.ExpiresAt.After(before.ExpiresAt) || !after.MFAVerified {
		t.Fatal("renewal did not preserve identity and MFA", err)
	}
	// Both requests authenticated before rotation. Only the first may win.
	if _, err = store.RenewSession(ctx, before, testDigest("late"), testDigest("late csrf"), 2*time.Hour); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("accepted a superseded renewal", err)
	}
	exec(`UPDATE sessions SET created_at=now()-interval '3 hours',expires_at=now()+interval '1 hour' WHERE id=$1`, after.ID)
	renew(token, csrf, secret, 409)
	var records int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE action='auth.session.renewed'").Scan(&records); err != nil || records != 1 {
		t.Fatal("incorrect renewal audit count", err)
	}
	if err = store.RevokeSession(ctx, after); err != nil {
		t.Fatal(err)
	}
	renew(token, csrf, secret, 401)
	if _, err = store.RenewSession(ctx, after, testDigest("revoked"), testDigest("new csrf"), 2*time.Hour); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("revoked session renewed", err)
	}
}
