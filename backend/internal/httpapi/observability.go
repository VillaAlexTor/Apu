package httpapi

import (
	"crypto/rand"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const requestIDHeader = "X-Request-ID"

var requestIDFormat = regexp.MustCompile("^req_[A-Z2-7]{26}$")

// Never log a raw URL, arbitrary client-supplied request ID, error or panic.
// HTTP route patterns describe the operation without recording resource IDs.
func (server *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		id := r.Header.Get(requestIDHeader)
		if !requestIDFormat.MatchString(id) || len(r.Header.Values(requestIDHeader)) != 1 {
			id = "req_" + rand.Text()
		}
		r.Header.Set(requestIDHeader, id)
		w.Header().Set(requestIDHeader, id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		response := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			if recover() != nil {
				server.logger.Error("handler panic", "request_id", id)
				if response.Status() == 0 {
					writeError(response, 500, "internal_error", "No pudimos completar la solicitud.")
				}
			}
			route := ""
			if rc := chi.RouteContext(r.Context()); rc != nil {
				route = rc.RoutePattern()
			}
			method := r.Method
			if !oneOf(method, "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS") {
				method = "OTHER"
			}
			status := response.Status()
			if status == 0 {
				status = http.StatusOK
			}
			server.logger.Info("http request",
				"request_id", id, "method", method, "path", route,
				"status", status, "duration_ms", time.Since(started).Milliseconds(),
			)
		}()
		next.ServeHTTP(response, r)
	})
}
