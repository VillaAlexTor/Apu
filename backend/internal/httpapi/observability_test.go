package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestCorrelationAndRedaction(t *testing.T) {
	var logs bytes.Buffer
	const sensitive = "private-test-value"
	const supplied = "req_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	server, err := New(&stubIdentityStore{}, nil, nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)), Config{Attempts: &memoryAttempts{}, AllowedOrigin: "http://localhost:3001"})
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler(func(http.ResponseWriter, *http.Request) { panic(sensitive) }, func(w http.ResponseWriter, r *http.Request) {
		server.internalError(w, r, errors.New("postgresql://"+sensitive))
	})
	seen := map[string]bool{}
	for _, tc := range []struct {
		method, path, id string
		status           int
	}{
		{"GET", "/healthz", sensitive, 500},
		{"GET", "/readyz", supplied, 500},
		{"GET", "/api/v1/auth/me", "", 401},
		{"GET", "/unknown/" + sensitive, sensitive, 404},
		{"PATCH", "/api/v1/auth/login", sensitive, 405},
		{"GET", "/api/v1/platform/tenants/" + sensitive + "/subscription", "", 401},
		{"OPTIONS", "/api/v1/auth/login", "", 204},
		{"GET", "/api/v1", "", 200},
	} {
		logs.Reset()
		req := httptest.NewRequest(tc.method, tc.path+"?token="+sensitive, strings.NewReader(sensitive))
		req.Header.Set("Origin", "http://localhost:3001")
		req.Header.Set("Authorization", "Bearer "+sensitive)
		req.Header.Set(requestIDHeader, tc.id)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		id := w.Header().Get(requestIDHeader)
		if w.Code != tc.status || !requestIDFormat.MatchString(id) || seen[id] || (tc.id == supplied && id != supplied) {
			t.Fatalf("%s: status %d request id %q", tc.path, w.Code, id)
		}
		seen[id] = true
		if w.Header().Get("Access-Control-Expose-Headers") != requestIDHeader+", Retry-After" {
			t.Fatal("inaccessible request id or retry interval")
		}
		if strings.Contains(logs.String()+w.Body.String(), sensitive) {
			t.Fatal("sensitive data in logs or response")
		}
		if tc.status >= 400 {
			var body struct {
				Error struct {
					ID string `json:"request_id"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.ID != id {
				t.Fatal("missing correlated error", err)
			}
		}
		lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
		var last struct {
			Status  int    `json:"status"`
			ID      string `json:"request_id"`
			Version string `json:"version"`
		}
		err := json.Unmarshal([]byte(lines[len(lines)-1]), &last)
		if err != nil || last.Status != tc.status || last.ID != id || last.Version != Version {
			t.Fatalf("log entry: %+v %v", last, err)
		}
	}
}
