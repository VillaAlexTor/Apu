package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
)

// This disposable fixture only exists in the test binary. It uses loopback
// and adb reverse inside an isolated emulator environment, never a live tenant.
func TestEmulatorRoundTrip(t *testing.T) {
	if os.Getenv("APU_TEST_EMULATOR") != "1" {
		t.Skip("requires the disposable APU Android emulator")
	}
	pool := familyTestDatabase(t)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO tenants(id,name,slug) VALUES ($1,'APU Test','emu')`, testTenantA)
	exec(`INSERT INTO subscriptions(tenant_id) VALUES ($1)`, testTenantA)
	exec(`INSERT INTO users(id,email,display_name) VALUES ($1,'emulator@example.invalid','Test')`, testUserID)
	exec(`INSERT INTO tenant_users(tenant_id,user_id,role) VALUES ($1,$2,'tenant_owner')`, testTenantA, testUserID)
	exec(`INSERT INTO families(id,tenant_id,created_by,name) VALUES ($1,$2,$3,'Emulador temporal')`, testFamilyID, testTenantA, testUserID)
	actor := family.Actor{UserID: testUserID, TenantID: testTenantA, Role: "tenant_owner"}
	devices := device.NewStore(pool)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	locations, err := devices.Locations(key)
	if err != nil {
		t.Fatal(err)
	}
	reports, err := devices.Reports(key)
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(identity.NewStore(pool), family.NewStore(pool), subscription.NewStore(pool, time.Hour, false), devices,
		slog.New(slog.NewJSONHandler(io.Discard, nil)), Config{Attempts: testAttempts(t, pool), Locations: locations, Reports: reports})
	if err != nil {
		t.Fatal(err)
	}
	handler := http.NewServeMux()
	var mu sync.Mutex
	var deviceID, lostBatch string
	var recovered, interruptedStop bool
	api := app.Handler(http.NotFound, http.NotFound)
	handler.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/locations") && !strings.HasSuffix(r.URL.Path, "/withdraw") {
			api.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		// First withdrawal never reaches the API. Android has already stopped
		// the foreground service and must finish the signed request on retry.
		if strings.HasSuffix(r.URL.Path, "/withdraw") {
			if !interruptedStop {
				interruptedStop = true
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			api.ServeHTTP(w, r)
			return
		}
		// Simulate a gateway failure after PostgreSQL committed the upload.
		// Never expose this fault injection in the production API binary.
		reply := httptest.NewRecorder()
		api.ServeHTTP(reply, r)
		if reply.Code == http.StatusAccepted {
			batch := r.Header.Get("Idempotency-Key")
			if lostBatch == "" {
				lostBatch = batch
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if batch == lostBatch {
				recovered = true
			}
		}
		w.WriteHeader(reply.Code)
	})
	finished := make(chan bool, 1)
	handler.HandleFunc("POST /fixture/{step}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		switch r.PathValue("step") {
		case "begin":
			code, err := devices.Issue(r.Context(), actor, testFamilyID)
			if err != nil {
				w.WriteHeader(500)
				return
			}
			deviceID = code.ID
			lostBatch, recovered, interruptedStop = "", false, false
			_, _ = io.WriteString(w, code.Code)
		case "propose":
			proposal := device.Proposal{Revision: 1, Code: "UYR-JK8-Y8U"}
			if _, err := reports.PanelProposal(ctx, actor, testFamilyID, deviceID, &proposal); err != nil {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "reviewed":
			page, err := reports.History(ctx, actor, testFamilyID, deviceID)
			if err != nil || len(page.Days) != 1 || page.Days[0].Snapshot == nil || len(page.Days[0].Apps) != 0 {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "shared", "erased":
			page, err := reports.History(ctx, actor, testFamilyID, deviceID)
			if err != nil {
				w.WriteHeader(500)
				return
			}
			if r.PathValue("step") == "shared" {
				if len(page.Days) != 1 || page.Days[0].Minutes != 95 || !page.Days[0].Partial ||
					len(page.Days[0].Apps) != 1 || page.Days[0].Apps[0].Name != "Lectura" {
					w.WriteHeader(409)
					return
				}
			} else if len(page.Days) != 0 {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "request":
			if _, err := locations.Request(r.Context(), actor, testFamilyID, deviceID); err != nil {
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
		case "check":
			if !recovered {
				w.WriteHeader(202)
				return
			}
			page, err := locations.History(r.Context(), actor, testFamilyID, deviceID, nil, 10)
			if err != nil {
				w.WriteHeader(403)
				return
			}
			for _, p := range page.Items {
				if p.Latitude == 0 && p.Longitude == 0 && p.Accuracy == 33 {
					var receipts int
					if err := pool.QueryRow(ctx, "SELECT count(*) FROM location_batches WHERE device_id=$1 AND batch_id=$2", deviceID, lostBatch).Scan(&receipts); err != nil || receipts != 1 {
						w.WriteHeader(500)
						return
					}
					var ciphertext []byte
					err = pool.QueryRow(ctx, "SELECT ciphertext FROM location_samples WHERE device_id=$1 AND event_id=$2", deviceID, p.EventID).Scan(&ciphertext)
					if err != nil || len(ciphertext) < 30 || bytes.Contains(ciphertext, []byte("latitude")) {
						w.WriteHeader(500)
						return
					}
					w.WriteHeader(204)
					return
				}
			}
			w.WriteHeader(202)
		case "closed":
			_, err := locations.History(r.Context(), actor, testFamilyID, deviceID, nil, 1)
			if !interruptedStop || !errors.Is(err, family.ErrNotFound) {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "finish":
			var revoked bool
			err := pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM devices WHERE id=$1", deviceID).Scan(&revoked)
			if err != nil || !revoked {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
			select {
			case finished <- true:
			default:
			}
		default:
			w.WriteHeader(404)
		}
	})
	listener, err := net.Listen("tcp", "127.0.0.1:8081")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	t.Log("Waiting for the isolated Android emulator")
	select {
	case <-finished:
	case <-time.After(10 * time.Minute):
		t.Fatal("emulator did not finish")
	}
}
