// Command apu-verify performs a read-only check of an explicitly provided
// HTTPS origin. Never load APU's application credentials or follow redirects.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/httpapi"
)

func main() {
	origin := flag.String("origin", "", "Origen HTTPS autorizado del panel y la API de APU")
	flag.Parse()
	if flag.NArg() != 0 || !validOrigin(*origin) {
		fmt.Fprintln(os.Stderr, "Indica un origen HTTPS con -origin, sin ruta, credenciales ni parámetros.")
		os.Exit(2)
	}
	if err := run(*origin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("OK · TLS verificado, panel, API %s y acceso anónimo rechazado.\n", httpapi.Version)
}

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || raw != "https://"+u.Host || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(u.Host, "*%") {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		return err == nil && port != 0
	}
	return true
}

func run(origin string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 64 << 10}
	defer transport.CloseIdleConnections()
	return verify(ctx, transport, origin)
}

func verify(ctx context.Context, transport http.RoundTripper, origin string) error {
	if !validOrigin(origin) {
		return errors.New("origen HTTPS inválido")
	}
	client := &http.Client{Transport: transport, Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, target := range []struct {
		path   string
		status int
	}{
		{"/", 200}, {"/api/v1", 200}, {"/api/v1/auth/me", 401},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+target.path, nil)
		if err != nil {
			return errors.New("no se pudo crear la solicitud")
		}
		req.Header.Set("Cache-Control", "no-cache")
		res, err := client.Do(req)
		if err != nil {
			var tlsErr *tls.CertificateVerificationError
			if errors.As(err, &tlsErr) {
				return errors.New("no se pudo verificar el certificado TLS")
			}
			return fmt.Errorf("%s · no se pudo completar la solicitud HTTPS", target.path)
		}
		err = validateResponse(res, target.path, target.status)
		if closeErr := res.Body.Close(); err == nil && closeErr != nil {
			return fmt.Errorf("%s · cierre incompleto de la respuesta", target.path)
		}
		if err != nil {
			return fmt.Errorf("%s · %w", target.path, err)
		}
	}
	return nil
}

func hsts(value string) bool {
	found := false
	for _, item := range strings.Split(value, ";") {
		key, v, ok := strings.Cut(strings.TrimSpace(item), "=")
		if !strings.EqualFold(strings.TrimSpace(key), "max-age") {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if !ok || found || err != nil || n == 0 {
			return false
		}
		found = true
	}
	return found
}

func deniesFraming(csp string) bool {
	for directive := range strings.SplitSeq(csp, ";") {
		fields := strings.Fields(directive)
		if len(fields) > 0 && strings.EqualFold(fields[0], "frame-ancestors") {
			return len(fields) == 2 && fields[1] == "'none'"
		}
	}
	return false
}

func validateResponse(res *http.Response, path string, want int) error {
	if res.StatusCode != want {
		return fmt.Errorf("HTTP %d, se esperaba %d", res.StatusCode, want)
	}
	if res.TLS == nil || res.TLS.Version < tls.VersionTLS12 || len(res.TLS.VerifiedChains) == 0 {
		return errors.New("el transporte no acredita TLS verificado")
	}
	if len(res.TLS.PeerCertificates) == 0 || time.Until(res.TLS.PeerCertificates[0].NotAfter) < 7*24*time.Hour {
		return errors.New("el certificado vence en menos de siete días")
	}
	h := res.Header
	if len(h.Values("Strict-Transport-Security")) != 1 || !hsts(h.Get("Strict-Transport-Security")) {
		return errors.New("falta una política HSTS activa y única")
	}
	for key, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	} {
		if len(h.Values(key)) != 1 || !strings.EqualFold(h.Get(key), want) {
			return fmt.Errorf("cabecera %s ausente o incorrecta", key)
		}
	}
	if len(h.Values("Set-Cookie")) != 0 && path != "/" {
		return errors.New("la API emitió una cookie en una comprobación anónima")
	}
	typ, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if path == "/" {
		if typ != "text/html" || !deniesFraming(h.Get("Content-Security-Policy")) {
			return errors.New("respuesta inesperada del panel")
		}
		return nil
	}
	if typ != "application/json" || len(h.Values("Cache-Control")) != 1 || !strings.EqualFold(h.Get("Cache-Control"), "no-store") || h.Get("X-Request-ID") == "" {
		return errors.New("respuesta inesperada o almacenable de la API")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	var body struct {
		Service, Status, Version string
		Error                    struct{ Code string }
	}
	if err != nil || len(raw) > 8192 || json.Unmarshal(raw, &body) != nil {
		return errors.New("respuesta JSON inválida")
	}
	if path == "/api/v1" {
		if body.Service != "apu-api" || body.Status != "ready" || body.Version != httpapi.Version {
			return errors.New("identidad o versión de API inesperada")
		}
	} else if body.Error.Code != "unauthorized" {
		return errors.New("respuesta anónima inesperada")
	}
	return nil
}
