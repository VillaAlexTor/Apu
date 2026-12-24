package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/location"
	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/coder/websocket"
)

func TestLocationPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Norte','norte')`, testTenantA)
	exec(`INSERT INTO subscriptions(tenant_id) VALUES ($1)`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name,password_hash) VALUES ($1,'user@example.invalid','Tutor','disabled')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'guardian')`, testTenantA, testUserID)
	exec(`INSERT INTO families(id,tenant_id,created_by,name) VALUES ($1,$2,$3,'Familia A')`, testFamilyID, testTenantA, testUserID)
	exec(`INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES ($1,$2,$3)`, testTenantA, testFamilyID, testUserID)
	actor := family.Actor{UserID: testUserID, TenantID: testTenantA, Role: "guardian"}
	const id = "33221100-0000-4000-8000-000000000001"
	key, registrationData := registration(t, device.Code{ID: id})
	exec(`INSERT INTO devices(id,tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
    VALUES($1,$2,$3,$4,'Test','1.0.0',$5,'pairing-v1')`, id, testTenantA, testFamilyID, testUserID, registrationData.PublicKey)
	store, err := device.NewStore(pool).Locations(bytes.Repeat([]byte{7}, 32))
	check(err, nil)
	var logs bytes.Buffer
	server, err := New(identity.NewStore(pool), family.NewStore(pool), subscription.NewStore(pool, time.Hour, false), store.Store,
		slog.New(slog.NewJSONHandler(&logs, nil)), Config{Attempts: testAttempts(t, pool), Locations: store, AllowedOrigin: "http://localhost:3001"})
	check(err, nil)
	h := server.Handler(http.NotFound, http.NotFound)
	startTestEvents(t, server, pool)
	seedSession(t, pool, testUserID, "tutor", false)
	const devices = testTenantPath + testTenantA + "/families/" + testFamilyID + "/devices"
	const panel = devices + "/" + id
	const phone = "/api/v1/devices/" + id
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		w := familyRequest(h, "tutor", method, path, body, familyCSRF, "")
		if w.Code != want {
			t.Fatalf("unexpected %s response %d (wanted %d)", method, w.Code, want)
		}
		if w.Code == 200 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("sensitive response cacheable")
		}
		return w.Body.Bytes()
	}
	if familyRequest(h, "tutor", "POST", panel+"/location-consents", "", "", "").Code != 403 {
		t.Fatal("request missing CSRF accepted")
	}
	request("GET", panel+"/locations", "", 404)
	var pending device.LocationStatus
	check(json.Unmarshal(request("POST", panel+"/location-consents", "", 201), &pending), nil)
	consent := pending.ID
	if pending.State != "pending" || consent == "" {
		t.Fatal("invalid consent state")
	}
	request("POST", panel+"/location-consents", "", 409)
	request("GET", panel+"/locations", "", 404)
	request("GET", strings.Replace(panel, testTenantA, testTenantB, 1)+"/locations", "", 403)
	_, err = store.History(ctx, actor, testFamilyID, id, nil, 10)
	check(err, family.ErrNotFound)
	i := 0
	proof := func(action string) device.Proof {
		i++
		p := device.Proof{Timestamp: time.Now().Unix(), Nonce: fmt.Sprintf("00000000-0000-4000-8000-%012d", i)}
		msg := fmt.Sprintf("apu-device-v1\nlocation-v1\n%s\n%s\n%s\n%d\n%s", consent, action, id, p.Timestamp, p.Nonce)
		p.Signature = signInstallation(t, key, msg)
		return p
	}
	grant := proof("grant")
	grantJSON, err := json.Marshal(grant)
	check(err, nil)
	request("POST", phone+"/location-consents/"+consent+"/withdraw", string(grantJSON), 401)
	request("POST", phone+"/location-consents/"+consent+"/grant", string(grantJSON), 204)
	if !bytes.Contains(request("GET", devices, "", 200), []byte(`"state":"active"`)) {
		t.Fatal("active consent not visible")
	}
	check(store.Decide(ctx, id, consent, true, grant), device.ErrProof)
	// The installation and the live panel use different API processes' state.
	_, httpServer := viewerInstance(t, secondPool(t, pool))
	defer httpServer.Close()
	eventsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + panel + "/locations/events"
	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return websocket.Dial(dialCtx, eventsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {"apu_session=tutor"}, "Origin": {origin}}})
	}
	if conn, res, e := dial("https://unrelated.invalid"); e == nil || res == nil || res.StatusCode != 403 {
		if conn != nil {
			_ = conn.CloseNow()
		}
		t.Fatal("cross-origin subscription accepted")
	}
	stream, _, err := dial("http://localhost:3001")
	check(err, nil)
	defer stream.CloseNow()
	read := func() ([]byte, error) {
		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, message, err := stream.Read(readCtx)
		return message, err
	}
	var ts time.Time
	check(pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&ts), nil)
	point := func(n int) string {
		return fmt.Sprintf(`{"event_id":"00000000-0000-4000-8000-%012d","latitude":1.234567,"longitude":0,"accuracy_m":1,"captured_at":"%s"}`, n, ts.UTC().Format(time.RFC3339Nano))
	}
	data := []byte(`{"samples":[` + point(1) + "," + point(2) + "]}")
	const batchID = "10000000-0000-4000-8000-000000000002"
	sign := func(b []byte) device.Proof { return proof(fmt.Sprintf("upload\n%s\n%x", batchID, sha256.Sum256(b))) }
	check(store.Ingest(ctx, id, consent, batchID, append(data, ' '), sign(data)), device.ErrProof)
	upload := func(b []byte, p device.Proof, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", phone+"/locations", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.Header.Set("Idempotency-Key", batchID)
		r.Header.Set("X-APU-Consent", consent)
		r.Header.Set("X-APU-Nonce", p.Nonce)
		r.Header.Set("X-APU-Timestamp", strconv.FormatInt(p.Timestamp, 10))
		r.Header.Set("X-APU-Signature", base64.StdEncoding.EncodeToString(p.Signature))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("upload got %d, want %d", w.Code, want)
		}
	}
	upload(make([]byte, location.MaxBodyBytes+1), sign(data), 413)
	upload(append(data, ' '), sign(data), 401)
	p := sign(data)
	upload(data, p, 202)
	message, err := read()
	check(err, nil)
	if string(message) != "refresh" {
		t.Fatal("unexpected socket payload")
	}
	upload(data, p, 401)
	upload(data, sign(data), 202)
	message, err = read()
	check(err, nil)
	if string(message) != "refresh" {
		t.Fatal("unexpected retry notification")
	}
	for range 2 {
		check(store.Ingest(ctx, id, consent, batchID, data, sign(data)), nil)
	}
	changed := []byte(`{"samples":[` + point(3) + "," + strings.Replace(point(2), "1.234567", "2.5", 1) + "]}")
	check(store.Ingest(ctx, id, consent, batchID, changed, sign(changed)), device.ErrConflict)
	upload(changed, sign(changed), 409)
	var auditCount int
	check(pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE action='location.ingested'").Scan(&auditCount), nil)
	if auditCount != 1 {
		t.Fatal("retry must not double count or create a partial batch")
	}
	const batch2 = "10000000-0000-4000-8000-000000000003"
	check(store.Ingest(ctx, id, consent, batch2, changed, proof(fmt.Sprintf("upload\n%s\n%x", batch2, sha256.Sum256(changed)))), device.ErrConflict)
	page, err := store.History(ctx, actor, testFamilyID, id, nil, 1)
	check(err, nil)
	if page.Latest == nil || page.Latest.ReceivedAt.IsZero() || page.Latest.Stale || page.RetainedAfter.IsZero() {
		t.Fatal("missing or stale synchronization status")
	}
	if len(page.Items) != 1 || !strings.HasSuffix(page.Items[0].EventID, "02") || page.Next == nil {
		t.Fatal("incorrect latest event or partial batch")
	}
	next, err := store.History(ctx, actor, testFamilyID, id, page.Next, 1)
	check(err, nil)
	if next.Latest != nil || len(next.Items) != 1 || !strings.HasSuffix(next.Items[0].EventID, "01") || next.Next != nil {
		t.Fatal("incorrect history pagination")
	}
	request("GET", panel+"/locations?limit=101", "", 400)
	request("GET", panel+"/locations?limit=1&limit=2", "", 400)
	request("GET", panel+"/locations?before=2026-01-01T00:00:00Z", "", 400)
	request("GET", panel+"/locations?day=2026-02-30", "", 400)
	request("GET", panel+"/locations?day=2026-01-01&day=2026-02-01", "", 400)
	request("GET", panel+"/locations?day=", "", 400)
	var filtered device.History
	localZone, err := time.LoadLocation("America/La_Paz")
	check(err, nil)
	day := page.Items[0].CapturedAt.In(localZone).Format(time.DateOnly)
	check(json.Unmarshal(request("GET", panel+"/locations?day="+day+"&limit=1", "", 200), &filtered), nil)
	if len(filtered.Items) != 1 || filtered.Items[0].EventID != page.Items[0].EventID {
		t.Fatal("calendar missed sample")
	}
	request("GET", panel+"/locations?event_id="+page.Next.EventID+"&before="+page.Next.CapturedAt.Format(time.RFC3339Nano), "", 200)
	if !bytes.Contains(request("GET", panel+"/locations?limit=1", "", 200), []byte("1.234567")) {
		t.Fatal("missing point in history")
	}
	zoneInput := func(id string, radius int) string {
		return fmt.Sprintf(`{"consentId":"%s","eventId":"%s","name":"Biblioteca","radius":%d}`, consent, id, radius)
	}
	request("POST", panel+"/geofences", zoneInput(page.Items[0].EventID, 200), 404)
	if strings.Contains(logs.String(), "1.234567") || strings.Contains(logs.String(), id) || strings.Contains(logs.String(), consent) {
		t.Fatal("privacy breach in logs")
	}
	exec("ALTER TABLE audit_log ADD CONSTRAINT fail_read CHECK(action<>'location.read') NOT VALID")
	if bytes.Contains(request("GET", panel+"/locations", "", 500), []byte("1.234567")) {
		t.Fatal("read without audit")
	}
	exec("ALTER TABLE audit_log DROP CONSTRAINT fail_read")
	exec("DELETE FROM family_guardians WHERE user_id=$1", testUserID)
	server.live.publish(realtime.Device, id)
	if _, err := read(); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("stream remained open after removal: %v", err)
	}
	if c, res, e := dial("http://localhost:3001"); e == nil || res == nil || res.StatusCode != 404 {
		if c != nil {
			_ = c.CloseNow()
		}
		t.Fatal("unassigned guardian subscribed")
	}
	request("GET", panel+"/locations", "", 404)
	_, err = store.History(ctx, actor, testFamilyID, id, nil, 1)
	check(err, family.ErrNotFound)
	exec("UPDATE subscriptions SET paused=true")
	check(store.Ingest(ctx, id, consent, batchID, data, sign(data)), subscription.ErrInactive)
	check(store.Decide(ctx, id, consent, false, proof("withdraw")), nil)
	exec("UPDATE subscriptions SET paused=false")
	check(store.Ingest(ctx, id, consent, batchID, data, sign(data)), location.ErrUnavailable)
	exec(`INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES ($1,$2,$3)`, testTenantA, testFamilyID, testUserID)
	check(json.Unmarshal(request("POST", panel+"/location-consents", "", 201), &pending), nil)
	request("DELETE", panel+"/location-consents/"+consent, "", 404)
	consent = pending.ID
	check(store.Decide(ctx, id, consent, true, proof("grant")), nil)
	if !bytes.Contains(request("GET", panel+"/locations", "", 200), []byte(`"items":[]`)) {
		t.Fatal("new grant exposed old points")
	}
	request("DELETE", panel+"/location-consents/"+consent, "", 204)
	request("GET", panel+"/locations", "", 404)
	exec("UPDATE location_samples SET captured_at=now()-interval '8 days'")
	preview, err := maintenance.Expire(ctx, pool, 10, false)
	check(err, nil)
	if preview["location_samples"] != 0 {
		t.Fatal("family plan should retain eight-day history")
	}
	const operator = "33221100-0000-4000-8000-000000000002"
	exec(`INSERT INTO users(id,email,display_name,password_hash,platform_role) VALUES ($1,'ops@example.invalid','Platform','disabled','platform_admin')`, operator)
	ops := subscription.Actor{TenantID: testTenantA, UserID: operator, Role: "platform_admin"}
	plans := subscription.NewStore(pool, time.Hour, false)
	changePlan := func(code string) {
		t.Helper()
		current, err := plans.Get(ctx, ops)
		check(err, nil)
		_, err = plans.Change(ctx, ops, subscription.Change{Version: current.Version, Action: "change_plan", PlanCode: code})
		check(err, nil)
	}
	changePlan("basic")
	changePlan("family")
	preview, err = maintenance.Expire(ctx, pool, 10, false)
	check(err, nil)
	if preview["location_samples"] != 2 {
		t.Fatal("upgrade restored previously expired points")
	}
	changePlan("basic")
	exec("UPDATE subscriptions SET paused=true")
	for _, apply := range []bool{false, true} {
		result, err := maintenance.Expire(ctx, pool, 1, apply)
		check(err, nil)
		if result["location_samples"] != 1 {
			t.Fatal("expected one expired sample per batch")
		}
	}
	result, err := maintenance.Expire(ctx, pool, 10, true)
	check(err, nil)
	if result["location_samples"] != 1 {
		t.Fatal("preview must not delete rows")
	}
	exec("UPDATE subscriptions SET paused=false")
	check(json.Unmarshal(request("POST", panel+"/location-consents", "", 201), &pending), nil)
	consent = pending.ID
	decision := func(action string) string {
		body, err := json.Marshal(struct {
			device.Proof
			Geofences bool `json:"geofences"`
		}{proof(action), true})
		check(err, nil)
		return string(body)
	}
	request("POST", phone+"/location-consents/"+consent+"/grant", decision("grant"), 401)
	changePlan("professional")
	request("POST", phone+"/location-consents/"+consent+"/grant", decision("grant-zones"), 204)
	check(pool.QueryRow(ctx, "SELECT history_days FROM location_consents WHERE id=$1", consent).Scan(&auditCount), nil)
	if auditCount != 7 {
		t.Fatal("upgrade extended a pending request")
	}
	changePlan("basic")
	check(pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&ts), nil)
	ref := []byte(`{"samples":[` + point(7) + "]}")
	upload(ref, sign(ref), 202)
	refID := "00000000-0000-4000-8000-000000000007"
	request("POST", panel+"/geofences", zoneInput(refID, 99), 400)
	request("POST", panel+"/geofences", zoneInput(page.Items[0].EventID, 200), 404)
	var zone location.Fence
	check(json.Unmarshal(request("POST", panel+"/geofences", zoneInput(refID, 200), 201), &zone), nil)
	request("POST", panel+"/geofences", zoneInput(refID, 300), 201)
	request("POST", panel+"/geofences", zoneInput(refID, 400), 201)
	request("POST", panel+"/geofences", zoneInput(refID, 500), 409)
	request("DELETE", panel+"/location-consents/"+consent+"/geofences/"+zone.ID, "", 204)
	request("DELETE", panel+"/location-consents/"+consent+"/geofences/"+zone.ID, "", 404)
	exec("UPDATE subscriptions SET plan_code='professional'")
	check(pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&ts), nil)
	fix := func(n int, outside bool, accuracy float64) string {
		pos := 1.234567
		if outside {
			pos = 1.25
		}
		return fmt.Sprintf(`{"event_id":"00000000-0000-4000-8000-%012d","latitude":%v,"longitude":0,"accuracy_m":%v,"captured_at":"%s"}`,
			n, pos, accuracy, ts.UTC().Add(time.Duration(n)*time.Second).Format(time.RFC3339Nano))
	}
	b := []byte(`{"samples":[` + strings.Join([]string{fix(13, false, 5), fix(11, true, 4), fix(10, false, 1), fix(12, false, 800)}, ",") + "]}")
	for range 2 {
		check(store.Ingest(ctx, id, consent, batch2, b, proof(fmt.Sprintf("upload\n%s\n%x", batch2, sha256.Sum256(b)))), nil)
	}
	late := []byte(`{"samples":[` + fix(9, true, 1) + "]}")
	const batch3 = "10000000-0000-4000-8000-000000000004"
	check(store.Ingest(ctx, id, consent, batch3, late, proof(fmt.Sprintf("upload\n%s\n%x", batch3, sha256.Sum256(late)))), nil)
	var events device.History
	check(json.Unmarshal(request("GET", panel+"/locations", "", 200), &events), nil)
	if len(events.Fences) != 2 || len(events.Events) != 4 || events.Events[0].Kind != "geofence.entered" || events.Events[3].Kind != "geofence.exited" {
		t.Fatal("incorrect state for reordered or uncertain fixes")
	}
	var emptyDay device.History
	check(json.Unmarshal(request("GET", panel+"/locations?day=2000-01-01", "", 200), &emptyDay), nil)
	if len(emptyDay.Events) != 0 || len(emptyDay.Items) != 0 || emptyDay.Latest != nil || len(emptyDay.Fences) != 2 {
		t.Fatal("calendar exposed another day or lost active zone definitions")
	}
	if strings.Contains(logs.String(), "Biblioteca") {
		t.Fatal("logged fence name")
	}
	exec("UPDATE location_samples SET captured_at=captured_at-interval '8 days'")
	exec("UPDATE geofences SET last_at=last_at-interval '8 days'")
	preview, err = maintenance.Expire(ctx, pool, 30, false)
	check(err, nil)
	if preview["location_samples"] != 6 {
		t.Fatal("upgrade extended original seven-day grant")
	}
	_, err = maintenance.Expire(ctx, pool, 30, true)
	check(err, nil)
	check(pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM geofences WHERE last_at IS NULL AND inside IS NULL)-(SELECT count(*) FROM geofence_events)").Scan(&auditCount), nil)
	if auditCount != 2 {
		t.Fatal("expired sample retained inferred state or alerts")
	}
	request("DELETE", panel+"/location-consents/"+consent, "", 204)
	check(pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM geofences)+(SELECT count(*) FROM geofence_events)").Scan(&auditCount), nil)
	if auditCount != 0 {
		t.Fatal("retained zones after withdrawal")
	}
}
