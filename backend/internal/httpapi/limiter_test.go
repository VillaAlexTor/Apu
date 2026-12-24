package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/attempts"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only for short HTTP unit tests. The window clock and concurrent writes are
// exercised against real PostgreSQL using two independent connection pools.
type memoryAttempts struct {
	mu     sync.Mutex
	counts map[string]int
}

func (m *memoryAttempts) Allow(_ context.Context, scope, key string, limit int, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.counts == nil {
		m.counts = make(map[string]int)
	}
	id := scope + ":" + key
	if m.counts[id] >= limit {
		return false, nil
	}
	m.counts[id]++
	return true, nil
}

func (m *memoryAttempts) Reset(_ context.Context, scope string, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range keys {
		delete(m.counts, scope+":"+key)
	}
	return nil
}

func testAttempts(t *testing.T, pool *pgxpool.Pool) *attempts.Store {
	t.Helper()
	s, err := attempts.New(pool, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type offlineAttempts struct{ memoryAttempts }

func TestChallengeRoutesShareIPBudget(t *testing.T) {
	s, _, h := authTestServer(t)
	s.challengeLimiter.limit = 2
	for i, path := range []string{"mfa/enroll", "mfa/enroll/confirm", "mfa/verify"} {
		w := authPost(h, path, "{}", "192.0.2.1:1200")
		if i < 2 && w.Code == 429 {
			t.Fatal("MFA limit exhausted too early")
		}
		if i == 2 && (w.Code != 429 || w.Header().Get("Retry-After") != "300") {
			t.Fatalf("challenge paths did not share a limit: %d", w.Code)
		}
	}
	if w := authPost(h, "mfa/verify", "{}", "192.0.2.2:1200"); w.Code == 429 {
		t.Fatal("other client also limited")
	}
}

func (*offlineAttempts) Allow(context.Context, string, string, int, time.Duration) (bool, error) {
	return false, errors.New("synthetic-storage-error")
}

func TestAttemptStoreFailureStopsProcessing(t *testing.T) {
	s, store, _ := authTestServer(t)
	offline := &offlineAttempts{}
	s.limiter.store, s.resetLimiter.store = offline, offline
	s.pairingLimiter.store, s.deviceLimiter.store = offline, offline
	s.challengeLimiter.store = offline
	h := s.Handler(http.NotFound, http.NotFound)
	for _, path := range []string{"login", "password/change", "activate", "password/reset/request", "password/reset/confirm", "session/renew", "mfa/enroll", "mfa/enroll/confirm", "mfa/verify"} {
		body := `{"currentPassword":"invalid"}`
		if path == "password/reset/request" {
			body = `{"email":"test@example.invalid"}`
		}
		w := authPost(h, path, body, "192.0.2.1:1200")
		if w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "limits_unavailable") ||
			strings.Contains(w.Body.String(), "synthetic-storage-error") || store.lookups != 0 {
			t.Fatalf("failed to stop %s before use (%d)", path, w.Code)
		}
	}
}
