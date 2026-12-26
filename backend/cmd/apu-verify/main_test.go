package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/VillaAlexTor/Apu/backend/internal/httpapi"
)

func TestOnlyExplicitOrigins(t *testing.T) {
	for _, s := range []string{"", "http://example.invalid", "https://", "https://u:p@example.invalid", "https://example.invalid/", "https://example.invalid?secret=unused", "https://example.invalid#fragment", "https://host:0", "https://host:65536", "https://*.example.invalid"} {
		if validOrigin(s) {
			t.Error("accepted ambiguous or non-HTTPS target")
		}
	}
	if !validOrigin("https://apu.test:8443") {
		t.Fatal("rejected explicit origin")
	}
	for _, h := range []string{"", "max-age=0", "max-age=1; MAX-AGE=0", "max-age=abc", "some-max-age=1"} {
		if hsts(h) {
			t.Error("accepted inactive HSTS")
		}
	}
}

func TestVerifyReadOnly(t *testing.T) {
	for _, mode := range []string{"normal", "redirect", "untrusted", "version", "public-session", "cache", "missing-hsts", "invalid-page", "conflicting-csp", "conflicting-cache", "cookie"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "GET" || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected method, query or credentials")
				}
				w.Header().Set("Strict-Transport-Security", "max-age=31536000")
				w.Header().Set("X-Frame-Options", "DENY")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Referrer-Policy", "no-referrer")
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Request-ID", "test")
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/":
					if mode == "redirect" {
						http.Redirect(w, r, "/other", http.StatusFound)
						return
					}
					if mode == "missing-hsts" {
						w.Header().Del("Strict-Transport-Security")
					}
					if mode != "invalid-page" {
						w.Header().Set("Content-Type", "text/html; charset=UTF-8")
					}
					w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
					if mode == "conflicting-csp" {
						w.Header().Set("Content-Security-Policy", "frame-ancestors *; frame-ancestors 'none'")
					}
					w.Header().Set("Set-Cookie", "unused=ignored; Secure; Path=/")
					_, _ = w.Write([]byte("<html><title>APU</title></html>"))
				case "/api/v1":
					version := httpapi.Version
					if mode == "version" {
						version = "mismatch"
					}
					if mode == "cache" {
						w.Header().Set("Cache-Control", "public")
					}
					if mode == "conflicting-cache" {
						w.Header().Add("Cache-Control", "public")
					}
					if mode == "cookie" {
						w.Header().Set("Set-Cookie", "unused=ignored; Secure; Path=/")
					}
					_, _ = fmt.Fprintf(w, `{"service":"apu-api","version":"%s","status":"ready"}`, version)
				case "/api/v1/auth/me":
					if mode != "public-session" {
						w.WriteHeader(401)
					}
					_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"private-marker"}}`))
				default:
					t.Error("followed a redirect or used unexpected path")
				}
			}))
			defer srv.Close()
			if mode == "untrusted" {
				if run(srv.URL) == nil {
					t.Fatal("accepted untrusted certificate")
				}
				return
			}
			err := verify(t.Context(), srv.Client().Transport, srv.URL)
			if (err == nil) != (mode == "normal") {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "private-marker") {
				t.Fatal("response body leaked")
			}
			if mode == "normal" && requests.Load() != 3 || mode == "redirect" && requests.Load() != 1 {
				t.Fatal("unexpected request count")
			}
		})
	}
}
