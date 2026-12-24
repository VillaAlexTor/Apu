package httpapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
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

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
)

func signInstallation(t *testing.T, key *ecdsa.PrivateKey, message string) []byte {
	t.Helper()
	hash := sha256.Sum256([]byte(message))
	signature, err := ecdsa.SignASN1(rand.Reader, key, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return signature
}

func registration(t *testing.T, c device.Code) (*ecdsa.PrivateKey, device.Confirmation) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	data := device.Confirmation{Code: c.Code, PairingID: c.ID, Alias: "Teléfono de prueba", AppVersion: "1.0.0", PublicKey: pub, Accepted: true, ConsentVersion: "pairing-v1"}
	message := "apu-pair-v1\n" + c.ID + "\n" + strings.ReplaceAll(c.Code, "-", "") + "\nTeléfono de prueba\n1.0.0\npairing-v1"
	data.Signature = signInstallation(t, key, message)
	return key, data
}

func TestDevicePostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	users, devices := identity.NewStore(pool), device.NewStore(pool)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Norte','norte'),($2,'Sur','sur')`, testTenantA, testTenantB)
	exec(`INSERT INTO subscriptions(tenant_id) SELECT id FROM tenants`)
	hash, err := password.Hash("pairing-test-password")
	if err != nil {
		t.Fatal(err)
	}
	member := func(tenant, token, role string) family.Actor {
		t.Helper()
		var u identity.User
		if err := pool.QueryRow(ctx, `INSERT INTO users(email,display_name,password_hash)
            VALUES($1,$2,$3) RETURNING id::text`, token+"@example.invalid", token, hash).Scan(&u.ID); err != nil {
			t.Fatal(err)
		}
		exec("INSERT INTO tenant_users(tenant_id,user_id,role) VALUES($1,$2,$3)", tenant, u.ID, role)
		seedSession(t, pool, u.ID, token, role != "guardian")
		return family.Actor{TenantID: tenant, UserID: u.ID, Role: role}
	}
	owner := member(testTenantA, "owner", "tenant_owner")
	tutor := member(testTenantA, "tutor", "guardian")
	member(testTenantA, "other", "guardian")
	member(testTenantB, "foreign", "tenant_admin")
	exec(`INSERT INTO families(id,tenant_id,created_by,name) VALUES ($1,$2,$3,'Familia A'),($4,$2,$3,'Familia B')`, testFamilyID, testTenantA, owner.UserID, testUserID)
	families := family.NewStore(pool)
	link := func(on bool) {
		t.Helper()
		if err := families.SetGuardian(ctx, owner, testFamilyID, tutor.UserID, on); err != nil {
			t.Fatal(err)
		}
	}
	link(true)
	server, err := New(users, families, subscription.NewStore(pool, time.Hour, true), devices,
		slog.New(slog.NewTextHandler(io.Discard, nil)), Config{Attempts: testAttempts(t, pool), AllowedOrigin: "http://localhost:3001"})
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler(http.NotFound, http.NotFound)
	request := func(token, method, path string, input any, want int) []byte {
		t.Helper()
		var body []byte
		if input != nil {
			body, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		w := familyRequest(h, token, method, path, string(body), familyCSRF, "")
		if w.Code != want {
			t.Fatalf("%s %s %s got %d want %d: %s", token, method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	const base = testTenantPath + testTenantA + "/families/"
	const codes = base + testFamilyID + "/pairing-codes"
	const list = base + testFamilyID + "/devices"
	const preview = "/api/v1/pairing/preview"
	const confirm = "/api/v1/pairing/confirm"
	request("foreign", "POST", codes, nil, 403)
	request("other", "POST", codes, nil, 404)
	request("tutor", "GET", base+testUserID+"/devices", nil, 404)
	if w := familyRequest(h, "owner", "POST", codes, "", "", ""); w.Code != 403 {
		t.Fatalf("CSRF bypass: %d", w.Code)
	}
	var code device.Code
	if err := json.Unmarshal(request("tutor", "POST", codes, nil, 201), &code); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(code.ExpiresAt); left > 301*time.Second || left < 290*time.Second {
		t.Fatalf("wrong TTL %v", left)
	}
	var shown device.Preview
	if !strings.Contains(string(request("tutor", "GET", codes+"/"+code.ID, nil, 200)), `"pending":true`) {
		t.Fatal("code not pending")
	}
	if err := json.Unmarshal(request("", "POST", preview, map[string]string{"code": strings.ToLower(code.Code)}, 200), &shown); err != nil {
		t.Fatal(err)
	}
	if shown.PairingID != code.ID || shown.FamilyName != "Familia A" || shown.TenantName != "Norte" || shown.ConsentVersion != "pairing-v1" {
		t.Fatalf("wrong preview %+v", shown)
	}
	key, c := registration(t, code)
	changed := c
	changed.Accepted = false
	request("", "POST", confirm, changed, 400)
	changed = c
	changed.Alias = "Changed"
	request("", "POST", confirm, changed, 400)
	var d device.Device
	if err := json.Unmarshal(request("", "POST", confirm, c, 201), &d); err != nil {
		t.Fatal(err)
	}
	if d.ID != shown.PairingID || d.FamilyID != testFamilyID || d.Modules == nil || len(d.Modules) != 0 ||
		d.FamilyName != shown.FamilyName || d.TenantName != shown.TenantName {
		t.Fatalf("unexpected device %+v", d)
	}
	request("", "POST", confirm, c, 400)
	if !strings.Contains(string(request("tutor", "GET", codes+"/"+code.ID, nil, 200)), `"pending":false`) {
		t.Fatal("redeemed code remains pending")
	}
	raw := string(request("tutor", "GET", list, nil, 200))
	if !strings.Contains(raw, d.ID) || strings.Contains(raw, "publicKey") || strings.Contains(raw, "signature") {
		t.Fatal("incorrect device list")
	}
	request("other", "GET", list, nil, 404)
	request("foreign", "GET", list, nil, 403)
	proof := func(action string, delta time.Duration) device.Proof {
		timestamp := time.Now().Add(delta).Unix()
		const nonce = "abcdabcd-1234-4444-aaaa-123456789012"
		msg := fmt.Sprintf("apu-device-v1\n%s\n%s\n%d\n%s", action, d.ID, timestamp, nonce)
		return device.Proof{Timestamp: timestamp, Nonce: nonce, Signature: signInstallation(t, key, msg)}
	}
	endpoint := "/api/v1/devices/" + d.ID
	check := proof("status", 0)
	request("", "POST", endpoint+"/status", proof("status", -time.Hour), 401)
	request("", "POST", endpoint+"/disconnect", check, 401)
	var recovered device.Device
	if err := json.Unmarshal(request("", "POST", endpoint+"/status", check, 200), &recovered); err != nil ||
		recovered.ID != shown.PairingID || recovered.FamilyName != shown.FamilyName || recovered.TenantName != shown.TenantName {
		t.Fatalf("lost confirmation could not be recovered: %+v %v", recovered, err)
	}
	request("", "POST", endpoint+"/status", check, 401)
	revoke := list + "/" + d.ID + "/revoke"
	credentials := map[string]string{"currentPassword": "pairing-test-password"}
	request("tutor", "POST", revoke, credentials, 403)
	request("owner", "POST", base+testUserID+"/devices/"+d.ID+"/revoke", credentials, 404)
	request("owner", "POST", revoke, map[string]string{"currentPassword": "bad"}, 401)
	exec("UPDATE subscriptions SET paused=true WHERE tenant_id=$1", testTenantA)
	request("owner", "POST", codes, nil, 403)
	request("owner", "POST", revoke, credentials, 204)
	request("", "POST", endpoint+"/status", proof("status", 0), 401)
	exec("UPDATE subscriptions SET paused=false WHERE tenant_id=$1", testTenantA)

	issue := func(actor family.Actor) device.Code {
		t.Helper()
		value, err := devices.Issue(ctx, actor, testFamilyID)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	invalid := func(value string) {
		t.Helper()
		if _, err := devices.Preview(ctx, value); !errors.Is(err, device.ErrCode) {
			t.Fatalf("expected bad code, got %v", err)
		}
	}
	code = issue(tutor)
	request("tutor", "DELETE", codes+"/"+code.ID, nil, 204)
	invalid(code.Code)
	code = issue(tutor)
	exec("UPDATE pairing_codes SET expires_at=now()-interval '1 minute'")
	invalid(code.Code)
	code = issue(tutor)
	wrong := code.Code[:len(code.Code)-1] + "A"
	if wrong == code.Code {
		wrong = code.Code[:len(code.Code)-1] + "B"
	}
	for range 5 {
		invalid(wrong)
	}
	invalid(code.Code)
	code = issue(tutor)
	if _, err := devices.Preview(ctx, code.Code); err != nil {
		t.Fatal(err)
	}
	link(false)
	invalid(code.Code)
	link(true)
	invalid(code.Code)

	operator := identity.User{ID: testUserID}
	exec(`INSERT INTO users(id,email,display_name,platform_role)
        VALUES ($1,'operator@example.invalid','Operator','platform_admin')`, operator.ID)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code = issue(tutor)
	_, err = devices.Preview(ctx, code.Code)
	must(err)
	_, err = families.Rename(ctx, owner, testFamilyID, "Familia A")
	must(err)
	_, err = devices.Preview(ctx, code.Code)
	must(err)
	_, err = families.Rename(ctx, owner, testFamilyID, "Familia renombrada")
	must(err)
	if pending, err := devices.Pending(ctx, tutor, testFamilyID, code.ID); err != nil || pending {
		t.Fatalf("stale pairing after rename: %v, %v", pending, err)
	}
	_, err = families.Rename(ctx, owner, testFamilyID, "Familia A")
	must(err)
	invalid(code.Code)

	// Restoring the same permissions must not make old links usable again.
	unaffected := issue(owner)
	code = issue(tutor)
	must(users.SetMembershipRole(ctx, operator, testTenantA, tutor.UserID, "tenant_admin"))
	must(users.SetMembershipRole(ctx, operator, testTenantA, tutor.UserID, "guardian"))
	invalid(code.Code)
	code = issue(tutor)
	must(users.SetUserStatus(ctx, operator, tutor.UserID, "suspended"))
	must(users.SetUserStatus(ctx, operator, tutor.UserID, "active"))
	invalid(code.Code)
	_, err = devices.Preview(ctx, unaffected.Code)
	must(err)
	must(users.SetTenantStatus(ctx, operator, testTenantA, "suspended"))
	must(users.SetTenantStatus(ctx, operator, testTenantA, "active"))
	invalid(unaffected.Code)

	code = issue(tutor)
	plans := subscription.NewStore(pool, time.Hour, true)
	billingActor := subscription.Actor{TenantID: testTenantA, UserID: operator.ID, Role: "platform_admin"}
	paused, err := plans.Change(ctx, billingActor, subscription.Change{Version: 1, Action: "pause"})
	must(err)
	_, err = plans.Change(ctx, billingActor, subscription.Change{Version: paused.Version, Action: "resume"})
	must(err)
	invalid(code.Code)

	first := issue(owner)
	if _, err := devices.Preview(ctx, first.Code); err != nil {
		t.Fatal(err)
	}
	key, c = registration(t, first)
	d, err = devices.Confirm(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Two phones can share a network. Exhausting the code and status
	// budgets must never prevent a valid signed disconnection.
	server.pairingLimiter = attemptLimiter{server.config.Attempts, "test-pairing", 1, time.Minute}
	server.deviceLimiter = attemptLimiter{server.config.Attempts, "test-device", 1, time.Minute}
	h = server.Handler(http.NotFound, http.NotFound)
	endpoint = "/api/v1/devices/" + d.ID
	request("", "POST", preview, map[string]string{"code": "invalid"}, 400)
	request("", "POST", confirm, c, 429)
	request("", "POST", endpoint+"/status", device.Proof{}, 401)
	request("", "POST", endpoint+"/status", device.Proof{}, 429)
	exec("UPDATE subscriptions SET paused=true WHERE tenant_id=$1", testTenantA)
	request("", "POST", endpoint+"/disconnect", proof("disconnect", 0), 204)
	request("", "POST", endpoint+"/disconnect", device.Proof{}, 429)
	exec("UPDATE subscriptions SET paused=false WHERE tenant_id=$1", testTenantA)
	if _, err := devices.Signed(ctx, d.ID, "status", proof("status", 0)); !errors.Is(err, device.ErrProof) {
		t.Fatal("key still active after self-disconnect")
	}
	first = issue(owner)
	second := issue(tutor)
	if _, err := devices.Preview(ctx, first.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Preview(ctx, second.Code); err != nil {
		t.Fatal(err)
	}
	// A previously allocated device leaves one available slot.
	exec("UPDATE subscriptions SET plan_code='basic' WHERE tenant_id=$1", testTenantA)
	exec(`INSERT INTO devices(tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
        VALUES ($1,$2,$3,'Existente','1.0',$4,'pairing-v1')`, testTenantA, testFamilyID, owner.UserID, c.PublicKey)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, next := range []device.Code{first, second} {
		_, input := registration(t, next)
		wg.Go(func() { _, err := devices.Confirm(ctx, input); results <- err })
	}
	wg.Wait()
	close(results)
	var winners int
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, subscription.ErrDeviceLimit) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("got %d devices in last slot", winners)
	}
	if _, err := devices.Issue(ctx, owner, testFamilyID); !errors.Is(err, subscription.ErrDeviceLimit) {
		t.Fatal("device limit not enforced")
	}
	events, err := users.PlatformAudit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.ResourceType == "device" || event.ResourceType == "pairing" {
			t.Fatal("exposed device event to operator")
		}
	}
}
