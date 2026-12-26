//go:build apu_edge_lab

// These mutating checks exist only in the isolated test executable. Neither
// the database name nor the HTTPS destination can be supplied by a caller.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
)

const (
	labOrigin   = "https://apu.test:8443"
	fixturePath = "/fixture/synthetic.json"
	tenantID    = "e29d36a7-2a9d-423e-b04f-59f2305f82f6"
	familyID    = "e29d36a7-2a9d-423e-b04f-59f2305f82f7"
	deviceID    = "e29d36a7-2a9d-423e-b04f-59f2305f82f8"
	familyURL   = "/api/v1/tenants/" + tenantID + "/families/" + familyID
	deviceURL   = familyURL + "/devices/" + deviceID
)

type fixture struct {
	Tutor, Other, Password, OwnerToken, CSRF, Session string
}

func readFixture(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile(fixturePath)
	var f fixture
	if err != nil || json.Unmarshal(data, &f) != nil || f.Session == "" {
		t.Fatal("fixture unavailable")
	}
	return f
}

func TestLabSeed(t *testing.T) {
	raw, err := os.ReadFile("/run/api/password")
	if err != nil {
		t.Fatal("missing ephemeral db configuration")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, "postgres://apu_app:"+strings.TrimSpace(string(raw))+"@postgres:5432/apu_edge_lab?sslmode=verify-full&sslrootcert=/run/trust/ca.crt")
	if err != nil {
		t.Fatal("could not connect to local PostgreSQL over verified TLS")
	}
	defer db.Close(ctx)
	var safe bool
	err = db.QueryRow(ctx, `SELECT current_database()='apu_edge_lab' AND current_user='apu_app' AND NOT rolsuper
        AND NOT has_database_privilege(current_database(), 'CREATE,TEMPORARY')
        AND NOT has_schema_privilege('public','CREATE')
        AND NOT has_any_column_privilege('audit_log','UPDATE')
        AND NOT has_table_privilege('audit_log','DELETE,TRUNCATE')
        AND NOT has_column_privilege('users','platform_role','INSERT,UPDATE')
        AND NOT has_column_privilege('usage_reports','ciphertext','SELECT')
        AND NOT has_any_column_privilege('goose_db_version','INSERT,UPDATE')
        AND (SELECT ssl FROM pg_stat_ssl WHERE pid=pg_backend_pid())
        AND NOT EXISTS (SELECT 1 FROM users) FROM pg_roles WHERE rolname=current_user`).Scan(&safe)
	if err != nil || !safe {
		t.Fatal("expected empty disposable database and unprivileged TLS connection")
	}
	secret := func() string {
		token, _, err := identity.NewSecret()
		if err != nil {
			t.Fatal("fixture secret")
		}
		return token
	}
	f := fixture{Password: rand.Text(), OwnerToken: secret(), CSRF: secret(), Session: secret()}
	hash, err := password.Hash(f.Password)
	if err != nil {
		t.Fatal("cannot prepare synthetic account")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal("fixture transaction")
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal("fixture statement failed")
		}
	}
	exec("INSERT INTO tenants(id,name,slug) VALUES($1,'Prueba','prueba')", tenantID)
	exec("INSERT INTO subscriptions(tenant_id) VALUES($1)", tenantID)
	member := func(role, email string) string {
		var id string
		if err := tx.QueryRow(ctx, "INSERT INTO users(email,display_name,password_hash) VALUES($1,'Prueba',$2) RETURNING id::text", email, hash).Scan(&id); err != nil {
			t.Fatal("fixture user")
		}
		exec("INSERT INTO tenant_users(tenant_id,user_id,role) VALUES($1,$2,$3)", tenantID, id, role)
		return id
	}
	owner := member("tenant_owner", "owner@example.invalid")
	f.Tutor = member("guardian", "tutor@example.invalid")
	f.Other = member("guardian", "other@example.invalid")
	for user, token := range map[string]string{owner: f.OwnerToken, f.Tutor: f.Session} {
		exec(`INSERT INTO sessions(user_id,token_hash,csrf_hash,expires_at,mfa_verified_at)
             VALUES($1,sha256($2::text::bytea),sha256($3::text::bytea),now()+interval '20 minutes',now())`, user, token, f.CSRF)
	}
	exec("INSERT INTO families(id,tenant_id,created_by,name) VALUES($1,$2,$3,'Familia de prueba')", familyID, tenantID, owner)
	exec("INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES($1,$2,$3)", tenantID, familyID, f.Tutor)
	exec(`INSERT INTO devices(id,tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
          VALUES($1,$2,$3,$4,'Prueba','1',gen_random_bytes(32),'pairing-v1')`, deviceID, tenantID, familyID, f.Tutor)
	exec("INSERT INTO location_consents(device_id,requested_by,version,history_days) VALUES($1,$2,'location-v1',1)", deviceID, f.Tutor)
	if tx.Commit(ctx) != nil {
		t.Fatal("could not commit fixture")
	}
	data, err := json.Marshal(f)
	if err != nil || os.WriteFile(fixturePath, data, 0600) != nil {
		t.Fatal("could not share the synthetic session")
	}
}

// Pin this client's trust to the disposable CA, even in a misconfigured lab.
func labClient(t *testing.T) *http.Client {
	ca, err := os.ReadFile("/run/trust/ca.crt")
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		t.Fatal("missing lab CA")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func call(t *testing.T, c *http.Client, method, path, token, csrf, payload string, want int, customize func(*http.Request)) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, labOrigin+path, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", labOrigin)
	if payload != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-apu_session", Value: token})
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if customize != nil {
		customize(req)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatalf("HTTPS %s: %v", method, err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("%s returned %d, expected %d", method, res.StatusCode, want)
	}
	if !hsts(res.Header.Get("Strict-Transport-Security")) {
		t.Fatal("missing edge protection")
	}
	if want >= 400 && res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("error cacheable")
	}
	if path == "/familia" {
		html, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		if err != nil || !bytes.Contains(html, []byte(tenantID)) {
			t.Fatal("protected dashboard did not render the expected tenant")
		}
		if bytes.Contains(html, []byte(token)) || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("protected dashboard exposed the session or allowed caching")
		}
	}
	return res
}

func openStream(t *testing.T, c *http.Client, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	id := "req_" + rand.Text()
	socket, _, err := websocket.Dial(ctx, "wss://apu.test:8443"+deviceURL+"/locations/events", &websocket.DialOptions{
		HTTPClient: c, HTTPHeader: http.Header{"Origin": {labOrigin}, "Cookie": {"__Host-apu_session=" + token}, "X-Request-ID": {id}},
	})
	if err != nil {
		t.Fatalf("WSS handshake: %v", err)
	}
	t.Cleanup(func() { _ = socket.CloseNow() })
	t.Log("stream", id)
	return socket
}

func TestLabHealthy(t *testing.T) {
	if err := run(labOrigin); err != nil {
		t.Fatal(err)
	}
	c, f := labClient(t), readFixture(t)
	for range 6 {
		res := call(t, c, "GET", "/api/v1/auth/me", f.Session, "", "", 200, nil)
		id := res.Header.Get("X-Request-ID")
		if !strings.HasPrefix(id, "req_") || len(id) != 30 {
			t.Fatal("missing request correlation")
		}
		t.Log("route", id)
	}
	call(t, c, "GET", deviceURL+"/usage", f.Session, "", "", 404, nil)
	call(t, c, "GET", "/familia", f.Session, "", "", 200, nil)
	openStream(t, c, f.Session)
}

func TestLabBoundary(t *testing.T) {
	c := labClient(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		call(t, c, "GET", path, "", "", "", 404, nil)
	}
	call(t, c, "GET", "/api/v1", "", "", "", 403, func(r *http.Request) { r.Host = "other.invalid" })
	call(t, c, "GET", "/api/v1", "", "", "", 403, func(r *http.Request) { r.Header.Set("Origin", "https://other.invalid") })
	// Malformed empty previews exercise only admission, without any codes.
	for n := 1; n <= 13; n++ {
		want := 400
		if n == 13 {
			want = 429
		}
		res := call(t, c, "POST", "/api/v1/pairing/preview", "", "", "{}", want, func(r *http.Request) {
			r.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", n))
			r.Header.Add("X-Forwarded-For", "198.51.100.9")
			r.Header.Set("X-Real-IP", "198.51.100.9")
		})
		if n == 13 && res.Header.Get("Retry-After") != "300" {
			t.Fatal("lost Retry-After")
		}
	}
}

func TestLabFlow(t *testing.T) {
	c, f := labClient(t), readFixture(t)
	data, _ := json.Marshal(map[string]string{"email": "tutor@example.invalid", "password": f.Password})
	res := call(t, c, "POST", "/api/v1/auth/login", "", "", string(data), 200, nil)
	var session, csrf string
	for _, cookie := range res.Cookies() {
		if !cookie.Secure || cookie.Domain != "" || cookie.Path != "/" {
			t.Fatal("unsafe cookie scope")
		}
		switch cookie.Name {
		case "__Host-apu_session":
			if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatal("session cookie policy")
			}
			session = cookie.Value
		case "__Host-apu_csrf":
			if cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatal("CSRF cookie policy")
			}
			csrf = cookie.Value
		}
	}
	if session == "" || csrf == "" {
		t.Fatal("missing secure cookies")
	}
	call(t, c, "POST", "/api/v1/auth/logout", session, "", "", 403, nil)
	call(t, c, "GET", "/api/v1/auth/me", session, "", "", 200, nil)
	socket := openStream(t, c, session)
	// Wait through the first 25 s heartbeat before changing access.
	time.Sleep(28 * time.Second)
	updated := call(t, c, "PUT", familyURL+"/guardians/"+f.Other, f.OwnerToken, f.CSRF, "", 204, nil)
	t.Log("change", updated.Header.Get("X-Request-ID"))
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	kind, msg, err := socket.Read(ctx)
	if err != nil || kind != websocket.MessageText || string(msg) != "refresh" {
		t.Fatal("expected refresh after heartbeat")
	}
	call(t, c, "DELETE", familyURL+"/guardians/"+f.Tutor, f.OwnerToken, f.CSRF, "", 204, nil)
	_, _, err = socket.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatal("removal did not close the socket")
	}
	call(t, c, "GET", familyURL, session, "", "", 404, nil)
	call(t, c, "PUT", familyURL+"/guardians/"+f.Tutor, f.OwnerToken, f.CSRF, "", 204, nil)
	call(t, c, "POST", "/api/v1/auth/logout", session, csrf, "", 204, nil)
	call(t, c, "GET", "/api/v1/auth/me", session, "", "", 401, nil)
}

func TestLabUnavailable(t *testing.T) {
	c := labClient(t)
	res := call(t, c, "GET", "/api/v1", "", "", "", 503, nil)
	if res.Header.Get("Retry-After") == "" {
		t.Fatal("missing retry guidance")
	}
	call(t, c, "GET", "/", "", "", "", 200, nil)
}
