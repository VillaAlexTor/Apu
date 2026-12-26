package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/attempts"
	"github.com/VillaAlexTor/Apu/backend/internal/database"
	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/httpapi"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/mailer"
	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
	"github.com/VillaAlexTor/Apu/backend/internal/mfa"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/jackc/pgx/v5/pgxpool"
)

const version = httpapi.Version

const localMFAEncryptionKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

type config struct {
	trustedProxies []netip.Prefix
	environment    string
	httpAddress    string
	databaseConfig *pgxpool.Config
	allowedOrigin  string
	cookieSecure   bool
	sessionTTL     time.Duration
	mfaKey         []byte
	locationKey    []byte
	resetBaseURL   string
	resetMailer    httpapi.ResetMailer
	exposeTokens   bool
	grace          time.Duration
	simulation     bool
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("apu api stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	rootContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.OpenAPI(rootContext, cfg.databaseConfig, cfg.environment)
	if err != nil {
		return errors.New("could not open PostgreSQL, check connection, schema and API role")
	}
	defer pool.Close()
	counters, err := attempts.New(pool, cfg.mfaKey)
	if err != nil {
		return errors.New("cannot initialize shared attempt limits")
	}

	devices := device.NewStore(pool)
	var locations *device.Locations
	if len(cfg.locationKey) > 0 {
		locations, err = devices.Locations(cfg.locationKey)
		if err != nil {
			return errors.New("cannot initialize location storage")
		}
	}
	var reports *device.Reports
	if cfg.usageEnabled() {
		reports, err = devices.Reports(cfg.locationKey)
		if err != nil {
			return errors.New("cannot initialize usage reports")
		}
	}
	api, err := httpapi.New(identity.NewStore(pool), family.NewStore(pool), subscription.NewStore(pool, cfg.grace, cfg.simulation), devices, logger, httpapi.Config{
		Attempts:                counters,
		TrustedProxies:          cfg.trustedProxies,
		Reports:                 reports,
		Locations:               locations,
		AllowedOrigin:           cfg.allowedOrigin,
		CookieSecure:            cfg.cookieSecure,
		SessionTTL:              cfg.sessionTTL,
		MFAEncryptionKey:        cfg.mfaKey,
		PasswordResetBaseURL:    cfg.resetBaseURL,
		ResetMailer:             cfg.resetMailer,
		ExposeDevelopmentTokens: cfg.exposeTokens,
	})
	if err != nil {
		return fmt.Errorf("create http api: %w", err)
	}

	stopEvents, err := api.StartRealtime(rootContext, pool, cfg.mfaKey)
	if err != nil {
		return errors.New("cannot initialize realtime delivery")
	}
	defer stopEvents()

	server := &http.Server{
		Addr:              cfg.httpAddress,
		Handler:           api.Handler(healthHandler(), readinessHandler(counters, pool, cfg.environment)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("apu api listening", "address", cfg.httpAddress, "environment", cfg.environment)
		serverErrors <- server.ListenAndServe()
	}()

	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	for {
		select {
		case <-cleanup.C:
			ctx, cancel := context.WithTimeout(rootContext, 2*time.Second)
			_, err := maintenance.ExpireAttempts(ctx, pool)
			slotErr := realtime.ExpireSlots(ctx, pool)
			cancel()
			if slotErr != nil && rootContext.Err() == nil {
				logger.Warn("could not expire websocket slots")
			}
			if err != nil && rootContext.Err() == nil {
				logger.Warn("could not expire attempt counters")
			}
		case <-rootContext.Done():
			shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownContext); err != nil {
				return fmt.Errorf("graceful shutdown: %w", err)
			}
			logger.Info("apu api stopped gracefully")
			return nil
		case err := <-serverErrors:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return fmt.Errorf("serve http: %w", err)
		}
	}
}

// The one-time report trial is deliberately excluded from deployed environments.
func (cfg config) usageEnabled() bool {
	return len(cfg.locationKey) == 32 && (cfg.environment == "test" || cfg.environment == "local" || cfg.environment == "ci")
}

func loadConfig() (config, error) {
	environment := envOrDefault("APU_ENV", "local")
	switch environment {
	case "local", "test", "ci", "staging", "production":
	default:
		return config{}, errors.New("APU_ENV must be local, test, ci, staging or production")
	}
	deployed := environment == "production" || environment == "staging"
	proxies, err := trustedProxies(os.Getenv("APU_TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return config{}, err
	}
	databaseURL := strings.TrimSpace(os.Getenv("APU_DATABASE_URL"))
	if databaseURL == "" {
		return config{}, errors.New("APU_DATABASE_URL is required")
	}
	dbConfig, err := database.ParseConfig(databaseURL, environment)
	if err != nil {
		return config{}, err
	}
	dbConfig.ConnConfig.RuntimeParams["application_name"] = "apu-api"
	sessionTTL, err := time.ParseDuration(envOrDefault("APU_SESSION_TTL", "12h"))
	if err != nil || sessionTTL < 15*time.Minute || sessionTTL > 7*24*time.Hour {
		return config{}, errors.New("APU_SESSION_TTL must be between 15m and 168h")
	}
	cookieSecure, err := strconv.ParseBool(envOrDefault("APU_COOKIE_SECURE", "false"))
	if err != nil {
		return config{}, errors.New("APU_COOKIE_SECURE must be true or false")
	}
	allowedOrigin := envOrDefault("APU_ALLOWED_ORIGIN", "http://localhost:3001")
	if !validOrigin(allowedOrigin, deployed) || (deployed && !cookieSecure) {
		return config{}, errors.New("APU_ALLOWED_ORIGIN must be an exact origin, with HTTPS and secure cookies in staging and production")
	}
	mfaKeyValue := envOrDefault("APU_MFA_ENCRYPTION_KEY", localMFAEncryptionKey)
	mfaKey, err := mfa.DecodeEncryptionKey(mfaKeyValue)
	if err != nil {
		return config{}, errors.New("APU_MFA_ENCRYPTION_KEY must be raw base64 for exactly 32 bytes")
	}
	if deployed && bytes.Equal(mfaKey, make([]byte, 32)) {
		return config{}, errors.New("staging and production require a dedicated APU_MFA_ENCRYPTION_KEY")
	}
	var locationKey []byte
	if encoded := strings.TrimSpace(os.Getenv("APU_FIELD_ENCRYPTION_KEY")); encoded != "" {
		locationKey, err = mfa.DecodeEncryptionKey(encoded)
		if err != nil || bytes.Equal(locationKey, make([]byte, 32)) || bytes.Equal(locationKey, mfaKey) {
			return config{}, errors.New("APU_FIELD_ENCRYPTION_KEY must be a separate nonzero 32-byte key in raw base64")
		}
	}
	exposeTokens, err := strconv.ParseBool(envOrDefault("APU_EXPOSE_DEVELOPMENT_TOKENS", "false"))
	if err != nil || (exposeTokens && environment != "local" && environment != "test") {
		return config{}, errors.New("APU_EXPOSE_DEVELOPMENT_TOKENS is only available in local or test")
	}
	grace, err := time.ParseDuration(envOrDefault("APU_SUBSCRIPTION_GRACE", "72h"))
	if err != nil || grace < 0 || grace > 30*24*time.Hour {
		return config{}, errors.New("APU_SUBSCRIPTION_GRACE must be between 0h and 720h")
	}
	simulation, err := strconv.ParseBool(envOrDefault("APU_BILLING_SIMULATOR", "false"))
	if err != nil || (simulation && environment != "local" && environment != "test") {
		return config{}, errors.New("APU_BILLING_SIMULATOR is only available in local or test")
	}
	resetBaseURL := strings.TrimSuffix(envOrDefault("APU_PASSWORD_RESET_BASE_URL", allowedOrigin), "/")
	if !validOrigin(resetBaseURL, deployed) || (deployed && resetBaseURL != allowedOrigin) {
		return config{}, errors.New("APU_PASSWORD_RESET_BASE_URL must be the dashboard origin, using HTTPS in staging and production")
	}
	smtpAddress := strings.TrimSpace(os.Getenv("APU_SMTP_ADDRESS"))
	var resetMailer httpapi.ResetMailer
	if smtpAddress != "" {
		host, port, err := net.SplitHostPort(smtpAddress)
		if err != nil || host == "" || !validPort(port) {
			return config{}, errors.New("APU_SMTP_ADDRESS must specify a host and a port")
		}
		if _, err := mail.ParseAddress(strings.TrimSpace(os.Getenv("APU_SMTP_FROM"))); err != nil {
			return config{}, errors.New("APU_SMTP_FROM must be a valid email address")
		}
		resetMailer = mailer.SMTP{
			Address:  smtpAddress,
			Username: strings.TrimSpace(os.Getenv("APU_SMTP_USERNAME")),
			Password: os.Getenv("APU_SMTP_PASSWORD"),
			From:     strings.TrimSpace(os.Getenv("APU_SMTP_FROM")),
			Timeout:  10 * time.Second,
		}
	}
	if deployed && smtpAddress == "" {
		return config{}, errors.New("staging and production require APU_SMTP_ADDRESS and APU_SMTP_FROM")
	}

	return config{
		trustedProxies: proxies,
		environment:    environment,
		httpAddress:    envOrDefault("APU_HTTP_ADDR", ":8080"),
		databaseConfig: dbConfig,
		allowedOrigin:  allowedOrigin,
		cookieSecure:   cookieSecure,
		sessionTTL:     sessionTTL,
		mfaKey:         mfaKey,
		locationKey:    locationKey,
		resetBaseURL:   resetBaseURL,
		resetMailer:    resetMailer,
		exposeTokens:   exposeTokens,
		grace:          grace,
		simulation:     simulation,
	}, nil
}

func trustedProxies(value string) ([]netip.Prefix, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var proxies []netip.Prefix
	for _, entry := range strings.Split(value, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil || prefix.Bits() == 0 || prefix.Masked() != prefix || prefix.Addr().Is4In6() ||
			prefix.Addr().IsUnspecified() || prefix.Addr().IsMulticast() {
			return nil, errors.New("APU_TRUSTED_PROXY_CIDRS requires explicit canonical IPv4 or IPv6 networks")
		}
		proxies = append(proxies, prefix)
	}
	return proxies, nil
}

func validPort(value string) bool {
	port, err := strconv.ParseUint(value, 10, 16)
	return err == nil && port > 0
}

func validOrigin(value string, httpsOnly bool) bool {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || value != u.Scheme+"://"+u.Host ||
		strings.Contains(u.Host, "*") || strings.HasSuffix(u.Host, ":") || (u.Port() != "" && !validPort(u.Port())) {
		return false
	}
	return u.Scheme == "https" || (!httpsOnly && u.Scheme == "http")
}

func healthHandler() http.HandlerFunc {
	return func(writer http.ResponseWriter, _ *http.Request) {
		writeStatus(writer, http.StatusOK, "ok")
	}
}

func readinessHandler(counters *attempts.Store, pool *pgxpool.Pool, environment string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), 2*time.Second)
		defer cancel()
		if counters.Ready(ctx) != nil || database.CheckAPIRole(ctx, pool, environment) != nil {
			writeStatus(writer, http.StatusServiceUnavailable, "database_unavailable")
			return
		}
		writeStatus(writer, http.StatusOK, "ready")
	}
}

func writeStatus(writer http.ResponseWriter, status int, state string) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_, _ = fmt.Fprintf(writer, `{"service":"apu-api","status":%q,"version":%q}`+"\n", state, version)
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
