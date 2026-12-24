package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/mfa"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/go-chi/chi/v5"
)

const maxRequestBody = 1 << 20

type identityStore interface {
	FindUserByEmail(context.Context, string) (identity.User, error)
	Memberships(context.Context, string) ([]identity.Membership, error)
	CreateSession(context.Context, identity.User, []byte, []byte, time.Time) (identity.Session, error)
	SessionByToken(context.Context, string) (identity.Session, error)
	ViewerSession(context.Context, string, [32]byte) (identity.Session, error)
	RevokeSession(context.Context, identity.Session) error
}

type Config struct {
	Attempts                AttemptStore
	TrustedProxies          []netip.Prefix
	Reports                 *device.Reports
	Locations               *device.Locations
	AllowedOrigin           string
	CookieSecure            bool
	SessionTTL              time.Duration
	MFAEncryptionKey        []byte
	PasswordResetBaseURL    string
	ResetMailer             ResetMailer
	ExposeDevelopmentTokens bool
}

const Version = "0.14.0"

type Server struct {
	live              changes
	store             identityStore
	families          familyStore
	subscriptions     subscriptionStore
	devices           deviceStore
	pairingLimiter    attemptLimiter
	deviceLimiter     attemptLimiter
	platform          platformStore
	security          securityStore
	logger            *slog.Logger
	config            Config
	limiter           attemptLimiter
	resetLimiter      attemptLimiter
	challengeLimiter  attemptLimiter
	passwordSlots     chan struct{}
	dummyPasswordHash string
	mfaEncryptor      *mfa.Encryptor
	now               func() time.Time
}

type contextKey string

const sessionContextKey contextKey = "session"

func New(store identityStore, families familyStore, subscriptions subscriptionStore, devices deviceStore, logger *slog.Logger, config Config) (*Server, error) {
	if config.Attempts == nil {
		return nil, errors.New("attempt store is required")
	}
	dummyHash, err := password.Hash("invalid-account-password")
	if err != nil {
		return nil, err
	}
	key := config.MFAEncryptionKey
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("generate ephemeral MFA key: %w", err)
		}
	}
	encryptor, err := mfa.NewEncryptor(key)
	if err != nil {
		return nil, err
	}
	return &Server{
		store:             store,
		families:          families,
		subscriptions:     subscriptions,
		devices:           devices,
		pairingLimiter:    attemptLimiter{config.Attempts, "pairing", 12, 5 * time.Minute},
		deviceLimiter:     attemptLimiter{config.Attempts, "device", 120, 5 * time.Minute},
		platform:          platformStoreFrom(store),
		security:          securityStoreFrom(store),
		logger:            logger.With("service", "apu-api", "version", Version),
		config:            config,
		limiter:           attemptLimiter{config.Attempts, "auth", 8, 15 * time.Minute},
		resetLimiter:      attemptLimiter{config.Attempts, "recovery", 5, 15 * time.Minute},
		challengeLimiter:  attemptLimiter{config.Attempts, "challenge", 120, 5 * time.Minute},
		passwordSlots:     make(chan struct{}, 4),
		dummyPasswordHash: dummyHash,
		mfaEncryptor:      encryptor,
		now:               time.Now,
	}, nil
}

func (server *Server) Handler(healthHandler, readinessHandler http.HandlerFunc) http.Handler {
	router := chi.NewRouter()
	router.Use(server.requestLogger)
	router.Use(server.cors)
	router.Use(server.proxyAddress)
	router.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "El recurso solicitado no existe.")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "La operación solicitada no está disponible.")
	})

	router.Get("/healthz", healthHandler)
	router.Get("/readyz", readinessHandler)
	router.Get("/api/v1", func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(writer, http.StatusOK, map[string]string{
			"service": "apu-api",
			"status":  "ready",
			"version": Version,
		})
	})
	router.Route("/api/v1/auth", func(router chi.Router) {
		router.Use(func(next http.Handler) http.Handler { return http.MaxBytesHandler(next, 32<<10) })
		router.Post("/login", server.login)
		router.With(server.limiter.byIP("activate")).Post("/activate", server.activateInvitation)
		router.Post("/password/reset/request", server.requestPasswordReset)
		router.With(server.limiter.byIP("reset-confirm")).Post("/password/reset/confirm", server.confirmPasswordReset)
		router.Route("/mfa", func(router chi.Router) {
			router.Use(server.challengeLimiter.byIP("mfa"))
			router.Post("/enroll", server.startMFAEnrollment)
			router.Post("/enroll/confirm", server.confirmMFAEnrollment)
			router.Post("/verify", server.verifyMFA)
		})
		router.Group(func(router chi.Router) {
			router.Use(server.authenticate)
			router.Get("/me", server.me)
			router.With(server.requireCSRF).Post("/session/renew", server.renewSession)
			router.With(server.requireCSRF).Post("/logout", server.logout)
			router.With(server.requireCSRF).Post("/password/change", server.changePassword)
		})
	})
	router.Route("/api/v1/platform", func(router chi.Router) {
		router.Use(server.authenticate)
		router.Use(server.requirePlatformAdmin)
		router.Get("/summary", server.platformSummary)
		router.Get("/tenants", server.platformTenants)
		router.With(server.requireCSRF).Post("/tenants", server.createTenant)
		router.With(server.requireCSRF).Patch("/tenants/{tenantID}/status", server.setTenantStatus)
		router.Get("/users", server.platformUsers)
		router.With(server.requireCSRF).Post("/invitations", server.createInvitation)
		router.With(server.requireCSRF).Post("/invitations/{invitationID}/revoke", server.revokeInvitation)
		router.With(server.requireCSRF).Patch("/users/{userID}/status", server.setUserStatus)
		router.With(server.requireCSRF).Post("/users/{userID}/sessions/revoke", server.revokeUserSessions)
		router.With(server.requireCSRF).Patch("/tenants/{tenantID}/users/{userID}", server.setMembershipRole)
		router.Get("/audit", server.platformAudit)
		const plan = "/tenants/{tenantID}/subscription"
		router.Get(plan, server.subscriptionHandler(true, server.getSubscription))
		router.With(server.requireCSRF).Patch(plan, server.subscriptionHandler(true, server.manageSubscription))
		router.With(server.requireCSRF).Post(plan+"/simulate", server.subscriptionHandler(true, server.simulatePayment))
	})
	router.Route("/api/v1/tenants/{tenantID}", func(router chi.Router) {
		router.Use(server.authenticate)
		server.familyRoutes(router)
		server.deviceRoutes(router)
		server.locationRoutes(router)

		router.Get("/subscription", server.subscriptionHandler(false, server.getSubscription))
		router.With(server.requireCSRF).Post("/subscription/cancel", server.subscriptionHandler(false, server.cancelSubscription))
	})
	router.Post("/api/v1/pairing/preview", server.installation("preview"))
	router.Post("/api/v1/pairing/confirm", server.installation("confirm"))
	router.Post("/api/v1/devices/{deviceID}/status", server.installation("status"))
	router.Post("/api/v1/devices/{deviceID}/disconnect", server.installation("disconnect"))
	router.Post("/api/v1/devices/{deviceID}/location-consents/{consentID}/grant", server.phoneLocation("grant"))
	router.Post("/api/v1/devices/{deviceID}/location-consents/{consentID}/withdraw", server.phoneLocation("withdraw"))
	router.Post("/api/v1/devices/{deviceID}/locations", server.phoneLocation("upload"))
	router.Post("/api/v1/devices/{deviceID}/usage", server.phoneUsage(false))
	router.Post("/api/v1/devices/{deviceID}/usage/erase", server.phoneUsage(true))
	router.Post("/api/v1/devices/{deviceID}/usage/proposal", server.reviewProposal)
	return router
}

func (server *Server) login(writer http.ResponseWriter, request *http.Request) {
	clientKey := clientIP(request)
	if !server.limiter.admit(writer, request, clientKey, tooManyAttempts) {
		return
	}

	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "La solicitud no tiene un formato válido.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if email == "" || len(email) > 320 || len(input.Password) == 0 || utf8.RuneCountInString(input.Password) > 1024 {
		server.invalidCredentials(writer)
		return
	}
	if !server.limiter.admit(writer, request, accountKey(email), tooManyAttempts) {
		return
	}

	user, err := server.store.FindUserByEmail(request.Context(), email)
	passwordHash := server.dummyPasswordHash
	if err == nil {
		if user.PasswordHash != "" {
			passwordHash = user.PasswordHash
		}
	} else if !errors.Is(err, identity.ErrNotFound) {
		server.internalError(writer, request, err)
		return
	}
	validPassword, verifyErr := server.verifyPassword(input.Password, passwordHash)
	if verifyErr != nil {
		server.internalError(writer, request, verifyErr)
		return
	}
	if err != nil || !validPassword || user.Status != "active" {
		server.invalidCredentials(writer)
		return
	}

	memberships, err := server.store.Memberships(request.Context(), user.ID)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	if requiresMFA(user, memberships) {
		if server.security == nil {
			server.internalError(writer, request, errors.New("security store is unavailable"))
			return
		}
		purpose := "mfa_enroll"
		mode := "enroll"
		if user.MFAEnabled {
			purpose = "mfa_verify"
			mode = "verify"
		}
		challenge, challengeHash, secretErr := identity.NewSecret()
		if secretErr != nil {
			server.internalError(writer, request, secretErr)
			return
		}
		if err := server.security.CreateAuthChallenge(request.Context(), user, purpose, challengeHash, server.now().UTC().Add(5*time.Minute)); err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				server.invalidCredentials(writer)
				return
			}
			server.internalError(writer, request, err)
			return
		}
		writeJSON(writer, http.StatusAccepted, map[string]any{"mfaRequired": true, "mode": mode, "challenge": challenge})
		return
	}
	server.createSessionResponse(writer, request, user, memberships, nil, nil)
}

func (server *Server) me(writer http.ResponseWriter, request *http.Request) {
	session := sessionFromContext(request.Context())
	writeJSON(writer, http.StatusOK, map[string]any{
		"expiresAt": session.ExpiresAt.UTC(),
		"user":      session.PublicUser(),
		"redirect":  identity.Destination(session.User, session.Memberships),
	})
}

func (server *Server) logout(writer http.ResponseWriter, request *http.Request) {
	session := sessionFromContext(request.Context())
	if err := server.store.RevokeSession(request.Context(), session); err != nil {
		server.internalError(writer, request, err)
		return
	}
	server.live.publish(realtime.Session, session.ID)
	server.clearAuthCookies(writer)
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		cookies := request.CookiesNamed(server.sessionCookieName())
		if len(cookies) != 1 || cookies[0].Value == "" {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "La sesión no es válida o ha expirado.")
			return
		}
		session, err := server.store.SessionByToken(request.Context(), cookies[0].Value)
		if err != nil {
			if !errors.Is(err, identity.ErrNotFound) {
				server.internalError(writer, request, err)
				return
			}
			// A stale in-flight response must not overwrite cookies issued
			// by a successful renewal in this or another tab.
			writeError(writer, http.StatusUnauthorized, "unauthorized", "La sesión no es válida o ha expirado.")
			return
		}
		if requiresMFA(session.User, session.Memberships) && !session.MFAVerified {
			server.clearAuthCookies(writer)
			writeError(writer, http.StatusUnauthorized, "mfa_required", "Debes verificar el segundo factor para continuar.")
			return
		}
		ctx := context.WithValue(request.Context(), sessionContextKey, session)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

func (server *Server) requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		session := sessionFromContext(request.Context())
		provided := singleHeader(request, "X-CSRF-Token")
		digest := sha256.Sum256([]byte(provided))
		if provided == "" || subtle.ConstantTimeCompare(digest[:], session.CSRFHash) != 1 {
			writeError(writer, http.StatusForbidden, "csrf_invalid", "La verificación de seguridad no es válida.")
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func (server *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Add("Vary", "Origin")
		origin := singleHeader(request, "Origin")
		if len(request.Header.Values("Origin")) > 0 && (origin == "" || origin != server.config.AllowedOrigin) {
			writeError(writer, http.StatusForbidden, "origin_forbidden", "El origen de la solicitud no está permitido.")
			return
		}
		if origin != "" {
			writer.Header().Set("Access-Control-Allow-Origin", origin)
			writer.Header().Set("Access-Control-Allow-Credentials", "true")
			writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token, Idempotency-Key, X-Request-ID")
			writer.Header().Set("Access-Control-Expose-Headers", requestIDHeader+", Retry-After")
			writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if request.Method == http.MethodOptions {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func (server *Server) setAuthCookies(writer http.ResponseWriter, sessionToken, csrfToken string, expiresAt time.Time) {
	http.SetCookie(writer, &http.Cookie{ // #nosec G124 -- Secure is mandatory in production. Local HTTP uses a different cookie name.
		Name:     server.sessionCookieName(),
		Value:    sessionToken,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   server.config.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(writer, &http.Cookie{ // #nosec G124 -- Browser reads this token for the CSRF header. Production requires Secure.
		Name:     server.csrfCookieName(),
		Value:    csrfToken,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: false,
		Secure:   server.config.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (server *Server) clearAuthCookies(writer http.ResponseWriter) {
	for _, cookieName := range []string{server.sessionCookieName(), server.csrfCookieName()} {
		http.SetCookie(writer, &http.Cookie{ // #nosec G124 -- Expire both cookies with the original name and transport policy.
			Name:     cookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  time.Unix(1, 0),
			HttpOnly: cookieName == server.sessionCookieName(),
			Secure:   server.config.CookieSecure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func (server *Server) sessionCookieName() string {
	if server.config.CookieSecure {
		return "__Host-apu_session"
	}
	return "apu_session"
}

func (server *Server) csrfCookieName() string {
	if server.config.CookieSecure {
		return "__Host-apu_csrf"
	}
	return "apu_csrf"
}

func (server *Server) invalidCredentials(writer http.ResponseWriter) {
	writeError(writer, http.StatusUnauthorized, "invalid_credentials", "El correo o la contraseña no son válidos.")
}

func (server *Server) internalError(writer http.ResponseWriter, request *http.Request, err error) {
	if errors.Is(err, errPasswordBusy) {
		writePasswordBusy(writer)
		return
	}
	server.logger.Error("request failed", "error_type", fmt.Sprintf("%T", err), "request_id", request.Header.Get(requestIDHeader))
	writeError(writer, http.StatusInternalServerError, "internal_error", "No pudimos completar la solicitud.")
}

func decodeJSON(writer http.ResponseWriter, request *http.Request, destination any) error {
	request.Body = http.MaxBytesReader(writer, request.Body, maxRequestBody)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain exactly one JSON value")
	}
	return nil
}

func writeJSON(writer http.ResponseWriter, status int, body any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(body); err != nil {
		slog.Error("encode response", "error_type", fmt.Sprintf("%T", err), "request_id", writer.Header().Get(requestIDHeader))
	}
}

func writeError(writer http.ResponseWriter, status int, code, message string) {
	writeJSON(writer, status, map[string]any{
		"error": map[string]string{"code": code, "message": message, "request_id": writer.Header().Get(requestIDHeader)},
	})
}

func sessionFromContext(ctx context.Context) identity.Session {
	session, _ := ctx.Value(sessionContextKey).(identity.Session)
	return session
}
