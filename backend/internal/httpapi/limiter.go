package httpapi

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/password"
)

// Keep email addresses out of the in-memory counters. Apply the same
// normalization and budget whether the account exists or not.
func accountKey(email string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "account:" + string(digest[:])
}

func writeAttemptLimit(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "900")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "Demasiados intentos. Inténtalo más tarde.")
}

func (server *Server) limitLinkAttempts(action string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !server.limiter.allow(action + ":" + remoteIP(r.RemoteAddr)) {
				writeAttemptLimit(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Each password operation currently needs 64 MiB. Only reserve capacity
// while computing, never while reading the body or waiting on PostgreSQL.
var errPasswordBusy = errors.New("password verification capacity reached")

func (server *Server) verifyPassword(value, hash string) (bool, error) {
	select {
	case server.passwordSlots <- struct{}{}:
		defer func() { <-server.passwordSlots }()
		return password.Verify(value, hash)
	default:
		return false, errPasswordBusy
	}
}

func (server *Server) hashPassword(value string) (string, error) {
	select {
	case server.passwordSlots <- struct{}{}:
		defer func() { <-server.passwordSlots }()
		return password.Hash(value)
	default:
		return "", errPasswordBusy
	}
}

func writePasswordBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "2")
	writeError(w, http.StatusServiceUnavailable, "auth_busy", "El servicio de acceso está ocupado. Vuelve a intentarlo en unos segundos.")
}

type attemptWindow struct {
	count     int
	expiresAt time.Time
}

type loginLimiter struct {
	mu        sync.Mutex
	attempts  map[string]attemptWindow
	nextSweep time.Time
	limit     int
	window    time.Duration
	now       func() time.Time
}

func newLoginLimiter(limit int, window time.Duration) *loginLimiter {
	return &loginLimiter{
		attempts: make(map[string]attemptWindow),
		limit:    limit,
		window:   window,
		now:      time.Now,
	}
}

func (limiter *loginLimiter) allow(key string) bool {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	now := limiter.now()
	// Discard inactive clients, including abandoned pairing attempts.
	if !now.Before(limiter.nextSweep) {
		for k, attempt := range limiter.attempts {
			if !now.Before(attempt.expiresAt) {
				delete(limiter.attempts, k)
			}
		}
		limiter.nextSweep = now.Add(min(limiter.window, time.Minute))
	}
	attempt := limiter.attempts[key]
	if !now.Before(attempt.expiresAt) {
		attempt = attemptWindow{expiresAt: now.Add(limiter.window)}
	}
	if attempt.count >= limiter.limit {
		limiter.attempts[key] = attempt
		return false
	}
	attempt.count++
	limiter.attempts[key] = attempt
	return true
}

func (limiter *loginLimiter) reset(key string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	delete(limiter.attempts, key)
}
