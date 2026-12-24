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
	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/coder/websocket"
)

func TestUsagePostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		must(err)
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'Norte','norte')`, testTenantA)
	exec(`INSERT INTO subscriptions(tenant_id) VALUES ($1)`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name,password_hash) VALUES ($1,'user@example.invalid','Tutor','disabled')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'guardian')`, testTenantA, testUserID)
	exec(`INSERT INTO families(id,tenant_id,created_by,name) VALUES ($1,$2,$3,'Prueba')`, testFamilyID, testTenantA, testUserID)
	const assign = `INSERT INTO family_guardians(tenant_id,family_id,user_id) VALUES ($1,$2,$3)`
	exec(assign, testTenantA, testFamilyID, testUserID)
	const id = "33221100-0000-4000-8000-000000000001"
	const rid = "33221100-0000-4000-8000-000000000002"
	const rid2 = "33221100-0000-4000-8000-000000000003"
	key, registrationData := registration(t, device.Code{ID: id})
	exec(`INSERT INTO devices(id,tenant_id,family_id,paired_by,alias,app_version,public_key,consent_version)
   VALUES($1,$2,$3,$4,'Test','1.0.0',$5,'pairing-v1')`, id, testTenantA, testFamilyID, testUserID, registrationData.PublicKey)
	store := device.NewStore(pool)
	reports, err := store.Reports(bytes.Repeat([]byte{4}, 32))
	must(err)
	var logs bytes.Buffer
	handler := func(repo *device.Reports) http.Handler {
		s, err := New(identity.NewStore(pool), family.NewStore(pool), subscription.NewStore(pool, time.Hour, false), store,
			slog.New(slog.NewJSONHandler(&logs, nil)), Config{Attempts: testAttempts(t, pool), Reports: repo, AllowedOrigin: "http://localhost:3001"})
		must(err)
		startTestEvents(t, s, pool)
		return s.Handler(http.NotFound, http.NotFound)
	}
	h := handler(reports)
	seedSession(t, pool, testUserID, "tutor", false)
	const panel = testTenantPath + testTenantA + "/families/" + testFamilyID + "/devices/" + id + "/usage"
	const phone = "/api/v1/devices/" + id + "/usage"
	read := func(path string, want int) device.UsageHistory {
		t.Helper()
		w := familyRequest(h, "tutor", "GET", path, "", familyCSRF, "")
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("read %d, wanted %d (%v)", w.Code, want, w.Header().Get("Cache-Control"))
		}
		var page device.UsageHistory
		if want == 200 {
			must(json.Unmarshal(w.Body.Bytes(), &page))
			if page.Days == nil {
				t.Fatal("nil days")
			}
		}
		return page
	}
	n := 0
	sign := func(action string) device.Proof {
		n++
		p := device.Proof{Timestamp: time.Now().Unix(), Nonce: fmt.Sprintf("00000000-0000-4000-8000-%012d", n)}
		p.Signature = signInstallation(t, key, fmt.Sprintf("apu-device-v1\n%s\n%s\n%d\n%s", action, id, p.Timestamp, p.Nonce))
		return p
	}
	status := func(rev int64, enabled, has bool) {
		t.Helper()
		d, e := store.Signed(ctx, id, "status", sign("status"))
		must(e)
		if d.Usage == nil || d.Usage.Revision != rev || d.Usage.Available != enabled || d.Usage.HasReports != has {
			t.Fatalf("status %+v", d.Usage)
		}
	}
	post := func(url, raw string, headers http.Header, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", url, strings.NewReader(raw))
		r.Header = headers.Clone()
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("post %d, wanted %d (%s)", w.Code, want, w.Body.String())
		}
	}
	share := func(body, rid string, rev int) http.Header {
		p := sign(fmt.Sprintf("usage-v1\nshare\n%d\n%s\n%x", rev, rid, sha256.Sum256([]byte(body))))
		headers := http.Header{}
		headers.Set("X-APU-Revision", strconv.Itoa(rev))
		headers.Set("X-APU-Nonce", p.Nonce)
		headers.Set("X-APU-Timestamp", strconv.FormatInt(p.Timestamp, 10))
		headers.Set("X-APU-Signature", base64.StdEncoding.EncodeToString(p.Signature))
		headers.Set("Idempotency-Key", rid)
		return headers
	}
	erase := func(rev, want int) {
		t.Helper()
		headers := http.Header{}
		headers.Set("X-APU-Revision", strconv.Itoa(rev))
		body, e := json.Marshal(sign(fmt.Sprintf("usage-v1\nerase\n%d", rev)))
		must(e)
		post(phone+"/erase", string(body), headers, want)
	}
	t.Run("signed timing proposals", func(t *testing.T) {
		const path = panel + "/proposal"
		const code = "UYR-JK8-Y8U"
		const body = `{"revision":1,"code":"UYR-JK8-Y8U"}`
		request := func(method, url, payload, csrf string, want int) device.Proposal {
			t.Helper()
			w := familyRequest(h, "tutor", method, url, payload, csrf, "")
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("proposal %s returned %d, wanted %d", method, w.Code, want)
			}
			var p device.Proposal
			if want == 200 {
				must(json.Unmarshal(w.Body.Bytes(), &p))
			}
			return p
		}
		review := func(proof device.Proof, want int) string {
			t.Helper()
			raw, err := json.Marshal(proof)
			must(err)
			return request("POST", phone+"/proposal", string(raw), "", want).Code
		}
		signed := func() device.Proof { return sign("usage-v1\nproposal") }
		if p := request("GET", path, "", "", 200); p.Revision != 1 || p.Code != "" || p.ExpiresAt != nil {
			t.Fatal("unexpected initial proposal")
		}
		request("GET", strings.Replace(path, testTenantA, testTenantB, 1), "", "", 403)
		request("POST", path, body, "", 403)
		request("POST", path+"?app=private", body, familyCSRF, 400)
		request("POST", path, strings.Replace(body, "Y8U", "Y8A", 1), familyCSRF, 400)
		request("POST", path, `{"revision":1,"code":"UYR-JK8-Y8U","name":"private"}`, familyCSRF, 400)
		request("DELETE", path+"/01", "", familyCSRF, 400)
		exec("ALTER TABLE audit_log ADD CONSTRAINT deny_proposed CHECK (action <> 'usage.proposed') NOT VALID")
		request("POST", path, body, familyCSRF, 500)
		exec("ALTER TABLE audit_log DROP CONSTRAINT deny_proposed")
		if review(signed(), 200) != "" {
			t.Fatal("unaudited write")
		}
		sent := request("POST", path, body, familyCSRF, 200)
		if sent.Revision != 2 || sent.Code != code || sent.ExpiresAt == nil || time.Until(*sent.ExpiresAt) < 23*time.Hour {
			t.Fatal("missing proposal or expiry")
		}
		var stored []byte
		must(pool.QueryRow(ctx, "SELECT ciphertext FROM limit_proposals").Scan(&stored))
		if len(stored) != 39 || bytes.Contains(stored, []byte(code)) {
			t.Fatal("proposal not encrypted")
		}
		request("POST", path, body, familyCSRF, 409)
		request("DELETE", path+"/2", "", "", 403)
		request("DELETE", path+"/1", "", familyCSRF, 409)
		review(sign("status"), 401)
		proof := signed()
		if review(proof, 200) != code {
			t.Fatal("phone could not review")
		}
		review(proof, 401)
		exec("UPDATE devices SET limit_revision=3")
		review(signed(), 500)
		exec("UPDATE devices SET limit_revision=2")
		exec("DELETE FROM family_guardians WHERE user_id=$1", testUserID)
		request("GET", path, "", "", 404)
		if review(signed(), 200) != "" {
			t.Fatal("removed guardian proposal visible")
		}
		exec(assign, testTenantA, testFamilyID, testUserID)
		if review(signed(), 200) != "" {
			t.Fatal("old assignment resurrected")
		}
		actor := family.Actor{TenantID: testTenantA, UserID: testUserID, Role: "guardian"}
		results := make(chan error, 2)
		start := make(chan struct{})
		for _, value := range []string{code, "5B7-JEA-GTA"} {
			go func() {
				<-start
				_, err := reports.PanelProposal(ctx, actor, testFamilyID, id, &device.Proposal{Revision: 2, Code: value})
				results <- err
			}()
		}
		close(start)
		first, second := <-results, <-results
		if !((first == nil && errors.Is(second, device.ErrConflict)) || (second == nil && errors.Is(first, device.ErrConflict))) {
			t.Fatalf("concurrent proposals: %v, %v", first, second)
		}
		exec("UPDATE limit_proposals SET expires_at=clock_timestamp()-interval '1 second'")
		if review(signed(), 200) != "" || request("GET", path, "", "", 200).ExpiresAt != nil {
			t.Fatal("expired proposal visible")
		}
		request("POST", path, strings.Replace(body, ":1", ":3", 1), familyCSRF, 200)
		exec("UPDATE subscriptions SET paused=true")
		request("POST", path, body, familyCSRF, 403)
		review(signed(), 403)
		request("DELETE", path+"/4", "", familyCSRF, 200)
		exec("UPDATE subscriptions SET paused=false")
		if review(signed(), 200) != "" || strings.Contains(logs.String(), code) {
			t.Fatal("proposal leaked")
		}
		request("POST", path, strings.Replace(body, ":1", ":5", 1), familyCSRF, 200)
	})
	status(1, true, false)
	today, e := time.Parse(time.DateOnly, read(panel, 200).Today)
	must(e)
	read(panel+"?day=x", 400)
	read(strings.Replace(panel, testTenantA, testTenantB, 1), 403)
	_, httpServer := viewerInstance(t, secondPool(t, pool))
	defer httpServer.Close()
	connect := func(origin string) (*websocket.Conn, *http.Response, error) {
		dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return websocket.Dial(dialCtx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+panel+"/events", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}, "Cookie": {"apu_session=tutor"}}})
	}
	reject := func(origin string, want int) {
		t.Helper()
		conn, res, err := connect(origin)
		if conn != nil {
			_ = conn.CloseNow()
		}
		if err == nil || res == nil || res.StatusCode != want {
			t.Fatalf("unexpected stream admission, expected %d", want)
		}
	}
	reject("https://unrelated.invalid", 403)
	conn, _, err := connect("http://localhost:3001")
	must(err)
	defer conn.CloseNow()
	readChange := func() {
		t.Helper()
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		kind, body, err := conn.Read(probe)
		if err != nil || kind != websocket.MessageText || string(body) != "refresh" {
			t.Fatalf("unexpected invalidation: %v", err)
		}
	}
	report := func(days, minutes int) string {
		return fmt.Sprintf(`{"day":"%s","minutes":%d,"apps":[{"name":"PruebaLectura","minutes":10}],"partial":false}`, today.AddDate(0, 0, -days).Format(time.DateOnly), minutes)
	}
	for _, raw := range []string{report(0, 1440), report(2, 45), report(-1, 45), report(1, 2)} {
		post(phone, raw, share(raw, rid, 1), 400)
	}
	raw, updated := report(1, 90), report(1, 75)
	signed := share(raw, rid, 1)
	dupe := signed.Clone()
	dupe.Add("X-APU-Revision", "1")
	post(phone, raw, dupe, 400)
	post(phone, strings.Repeat(" ", 8193), signed, 413)
	post(phone, updated, signed, 401)
	post(phone, raw, signed, 204)
	readChange()
	_ = conn.CloseNow()
	post(phone, raw, signed, 401)
	post(phone, raw, share(raw, rid, 1), 204)
	post(phone, updated, share(updated, rid, 2), 409)
	status(2, true, true)
	var sealed []byte
	must(pool.QueryRow(ctx, "SELECT ciphertext FROM usage_reports").Scan(&sealed))
	if bytes.Contains(sealed, []byte("PruebaLectura")) {
		t.Fatal("plaintext app")
	}
	page := read(panel, 200)
	if len(page.Days) != 1 || page.Days[0].Minutes != 90 || page.Days[0].Apps[0].Name != "PruebaLectura" {
		t.Fatal("bad decrypted report")
	}
	exec("DELETE FROM family_guardians WHERE user_id=$1", testUserID)
	read(panel, 404)
	reject("http://localhost:3001", 404)
	exec(assign, testTenantA, testFamilyID, testUserID)
	exec("UPDATE usage_reports SET report_id=$1", rid2)
	read(panel, 500)
	exec("UPDATE usage_reports SET report_id=$1", rid)
	exec("ALTER TABLE audit_log ADD CONSTRAINT deny_usage CHECK (resource_type <> 'usage') NOT VALID")
	read(panel, 500)
	post(phone, updated, share(updated, rid2, 2), 500)
	status(2, true, true)
	exec("ALTER TABLE audit_log DROP CONSTRAINT deny_usage")
	post(phone, updated, share(updated, rid2, 2), 204)
	if d := read(panel, 200).Days; len(d) != 1 || d[0].Minutes != 75 {
		t.Fatal("not replaced")
	}
	status(3, true, true)
	erase(2, 409)
	exec("UPDATE subscriptions SET paused=true")
	status(3, false, true)
	post(phone, raw, share(raw, rid, 3), 403)
	h = handler(nil)
	read(panel, 404)
	post(phone, raw, share(raw, rid, 3), 403)
	erase(3, 204)
	status(4, false, false)
	exec("UPDATE subscriptions SET paused=false")
	h = handler(reports)
	post(phone, raw, share(raw, rid, 3), 409)
	if len(read(panel, 200).Days) != 0 {
		t.Fatal("resurrected")
	}
	post(phone, raw, share(raw, rid, 4), 204)
	exec("UPDATE usage_reports SET day=(now() AT TIME ZONE 'America/La_Paz')::date-7")
	if len(read(panel, 200).Days) != 0 {
		t.Fatal("expired report exposed")
	}
	for _, apply := range []bool{false, true} {
		counts, e := maintenance.Expire(ctx, pool, 10, apply)
		must(e)
		if counts["usage_reports"] != 1 {
			t.Fatal("usage cleanup failed")
		}
	}
	post(phone, raw, share(raw, rid, 5), 204)
	snapshot := func(at time.Time) string {
		return fmt.Sprintf(`{"day":"%s","minutes":0,"partial":false,"apps":[],"snapshot":{"batteryPercent":84,"charging":false,"internet":"offline","observedAt":"%s"}}`,
			at.In(time.FixedZone("BOT", -4*3600)).Format(time.DateOnly), at.UTC().Truncate(time.Minute).Format(time.RFC3339))
	}
	now := time.Now()
	for _, at := range []time.Time{now.Add(-25 * time.Minute), now.Add(8 * time.Minute)} {
		body := snapshot(at)
		post(phone, body, share(body, rid2, 6), 400)
	}
	withState := snapshot(now)
	post(phone, withState, share(withState, rid2, 6), 204)
	days := read(panel, 200).Days
	if len(days) != 2 || days[0].Snapshot == nil || days[0].Snapshot.BatteryPercent != 84 || days[1].Snapshot != nil {
		t.Fatal("unexpected snapshot scope")
	}

	// Two previews built from the same revision cannot overwrite one another.
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range 2 {
		reportID := fmt.Sprintf("33221100-0000-4000-8000-%012d", i+4)
		body := []byte(report(1, 100+i))
		p := sign(fmt.Sprintf("usage-v1\nshare\n7\n%s\n%x", reportID, sha256.Sum256(body)))
		go func() { <-start; results <- reports.Share(ctx, id, reportID, 7, body, p) }()
	}
	close(start)
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, device.ErrConflict)) || (b == nil && errors.Is(a, device.ErrConflict))) {
		t.Fatalf("concurrent reports: %v, %v", a, b)
	}
	status(8, true, true)
	_, err = store.Signed(ctx, id, "disconnect", sign("disconnect"))
	must(err)
	read(panel, 404)
	post(phone, updated, share(updated, rid2, 6), 401)
	var count int
	must(pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM usage_reports) + (SELECT count(*) FROM limit_proposals)").Scan(&count))
	if count != 0 || strings.Contains(logs.String(), "PruebaLectura") {
		t.Fatal("unexpected retention")
	}
}
