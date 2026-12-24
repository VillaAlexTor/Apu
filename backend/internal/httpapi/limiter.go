package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/password"
)

// Apply the same normalization and budget whether the account exists or not.
func accountKey(email string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "account:" + string(digest[:])
}

func writeAttemptLimit(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "900")
	writeError(w, http.StatusTooManyRequests, "rate_limited", tooManyAttempts)
}

func (l *attemptLimiter) byIP(action string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.admit(w, r, action+":"+clientIP(r), tooManyAttempts) {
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

// AttemptStore is mandatory. The only in-process implementation lives in tests.
type AttemptStore interface {
	Allow(context.Context, string, string, int, time.Duration) (bool, error)
	Reset(context.Context, string, ...string) error
}

type attemptLimiter struct {
	store  AttemptStore
	scope  string
	limit  int
	window time.Duration
}

const tooManyAttempts = "Demasiados intentos. Inténtalo más tarde."

var errAttemptsUnavailable = errors.New("attempt store unavailable")

func (l *attemptLimiter) allow(ctx context.Context, key string) (bool, error) {
	allowed, err := l.store.Allow(ctx, l.scope, key, l.limit, l.window)
	if err != nil {
		return false, errAttemptsUnavailable
	}
	return allowed, nil
}

func (l *attemptLimiter) reset(ctx context.Context, keys ...string) error {
	if err := l.store.Reset(ctx, l.scope, keys...); err != nil {
		return errAttemptsUnavailable
	}
	return nil
}

func writeAttemptsUnavailable(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "2")
	writeError(w, http.StatusServiceUnavailable, "limits_unavailable", "No se pudo verificar el límite. Vuelve a intentarlo en unos segundos.")
}

func (l *attemptLimiter) admit(w http.ResponseWriter, r *http.Request, key, message string) bool {
	allowed, err := l.allow(r.Context(), key)
	if err != nil {
		writeAttemptsUnavailable(w)
	} else if !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(l.window/time.Second)))
		writeError(w, http.StatusTooManyRequests, "rate_limited", message)
	}
	return allowed
}
