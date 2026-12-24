package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/mfa"
	"github.com/VillaAlexTor/Apu/backend/internal/password"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
)

type ResetMailer interface {
	SendPasswordReset(context.Context, string, string) error
}

type securityStore interface {
	CreateAuthChallenge(context.Context, identity.User, string, []byte, time.Time) error
	AuthChallengeByToken(context.Context, string, string) (identity.AuthChallenge, error)
	SetAuthChallengeSecret(context.Context, string, []byte) ([]byte, error)
	RecordAuthChallengeFailure(context.Context, string) error
	CreateMFASession(context.Context, identity.MFAProof, []byte, []byte, time.Time) (identity.Session, error)
	CreatePasswordReset(context.Context, identity.User, []byte, time.Time) error
	ResetPassword(context.Context, string, string) (string, error)
	ChangePassword(context.Context, identity.User, string) error
	RenewSession(context.Context, identity.Session, []byte, []byte, time.Duration) (time.Time, error)
}

func securityStoreFrom(store identityStore) securityStore {
	security, _ := store.(securityStore)
	return security
}

var (
	errReauthMissing = errors.New("current password missing")
	errReauthFailed  = errors.New("current password invalid")
	errReauthLimited = errors.New("too many password attempts")
)

func (server *Server) reauthenticate(r *http.Request, current string) error {
	user := sessionFromContext(r.Context()).User
	if current == "" {
		return errReauthMissing
	}
	key := "reauth:" + user.ID
	allowed, err := server.limiter.allow(r.Context(), key)
	if err != nil {
		return err
	}
	if !allowed {
		return errReauthLimited
	}
	valid, err := server.verifyPassword(current, user.PasswordHash)
	if err != nil {
		return err
	}
	if !valid {
		return errReauthFailed
	}
	return server.limiter.reset(r.Context(), key)
}

func writeReauthError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errAttemptsUnavailable):
		writeAttemptsUnavailable(w)
	case errors.Is(err, errReauthMissing):
		writeError(w, 400, "invalid_request", "Confirma la acción con tu contraseña actual.")
	case errors.Is(err, errReauthFailed):
		writeError(w, 401, "current_password_invalid", "La contraseña actual no es válida.")
	case errors.Is(err, errReauthLimited):
		writeAttemptLimit(w)

	default:
		return false
	}
	return true
}

func requiresMFA(user identity.User, memberships []identity.Membership) bool {
	if user.MFAEnabled || (user.PlatformRole != nil && *user.PlatformRole == "platform_admin") {
		return true
	}
	for _, membership := range memberships {
		if membership.Role == "tenant_owner" || membership.Role == "tenant_admin" {
			return true
		}
	}
	return false
}

func (server *Server) createSessionResponse(
	writer http.ResponseWriter,
	request *http.Request,
	user identity.User,
	memberships []identity.Membership,
	proof *identity.MFAProof,
	extra map[string]any,
) {
	sessionToken, tokenHash, err := identity.NewSecret()
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	csrfToken, csrfHash, err := identity.NewSecret()
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	expiresAt := server.now().UTC().Add(server.config.SessionTTL)
	var session identity.Session
	mfaVerified := proof != nil
	if mfaVerified {
		session, err = server.security.CreateMFASession(request.Context(), *proof, tokenHash, csrfHash, expiresAt)
	} else {
		session, err = server.store.CreateSession(request.Context(), user, tokenHash, csrfHash, expiresAt)
	}
	if mfaVerified && errors.Is(err, identity.ErrConflict) {
		_ = server.security.RecordAuthChallengeFailure(request.Context(), proof.Challenge.ID)
		writeError(writer, http.StatusUnauthorized, "mfa_code_invalid", "El código no es válido, ya fue utilizado o expiró.")
		return
	}
	if errors.Is(err, identity.ErrNotFound) {
		if mfaVerified {
			server.invalidMFAChallenge(writer)
		} else {
			server.invalidCredentials(writer)
		}
		return
	}
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	session.Memberships = memberships
	session.MFAVerified = mfaVerified
	// The session has already committed. A failed reset can only retain the
	// previous attempt budget; don't strand a session or a consumed MFA code.
	buckets := []string{clientIP(request), accountKey(user.Email)}
	if mfaVerified {
		buckets = append(buckets, "mfa:"+user.ID)
	}
	if err := server.limiter.reset(request.Context(), buckets...); err != nil {
		server.logger.Warn("attempt reset unavailable", "request_id", request.Header.Get(requestIDHeader))
	}
	server.setAuthCookies(writer, sessionToken, csrfToken, expiresAt)
	body := map[string]any{
		"user":      session.PublicUser(),
		"redirect":  identity.Destination(user, memberships),
		"csrfToken": csrfToken,
		"expiresAt": expiresAt,
	}
	for key, value := range extra {
		body[key] = value
	}
	writeJSON(writer, http.StatusOK, body)
}

func (server *Server) startMFAEnrollment(writer http.ResponseWriter, request *http.Request) {
	if server.security == nil {
		server.internalError(writer, request, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		Challenge string `json:"challenge"`
	}
	if err := decodeJSON(writer, request, &input); err != nil || !identity.ValidSecret(input.Challenge) {
		server.invalidMFAChallenge(writer)
		return
	}
	challenge, err := server.security.AuthChallengeByToken(request.Context(), input.Challenge, "mfa_enroll")
	if err != nil || challenge.User.MFAEnabled {
		server.invalidMFAChallenge(writer)
		return
	}
	var secret string
	if len(challenge.PendingSecretEncrypted) == 0 {
		secret, err = mfa.GenerateSecret()
		if err == nil {
			var encrypted []byte
			encrypted, err = server.mfaEncryptor.Encrypt(secret)
			if err == nil {
				encrypted, err = server.security.SetAuthChallengeSecret(request.Context(), challenge.ID, encrypted)
				if err == nil {
					secret, err = server.mfaEncryptor.Decrypt(encrypted)
				}
			}
		}
	} else {
		secret, err = server.mfaEncryptor.Decrypt(challenge.PendingSecretEncrypted)
	}
	if err != nil {
		server.writeSecurityError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{
		"secret":          secret,
		"provisioningUri": mfa.ProvisioningURI("APU", challenge.User.Email, secret),
	})
}

func (server *Server) confirmMFAEnrollment(writer http.ResponseWriter, request *http.Request) {
	if server.security == nil {
		server.internalError(writer, request, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if err := decodeJSON(writer, request, &input); err != nil || !identity.ValidSecret(input.Challenge) {
		server.invalidMFAChallenge(writer)
		return
	}
	challenge, err := server.security.AuthChallengeByToken(request.Context(), input.Challenge, "mfa_enroll")
	if err != nil || len(challenge.PendingSecretEncrypted) == 0 || challenge.User.MFAEnabled {
		server.invalidMFAChallenge(writer)
		return
	}
	if !server.limiter.admit(writer, request, "mfa:"+challenge.User.ID, tooManyAttempts) {
		return
	}
	secret, err := server.mfaEncryptor.Decrypt(challenge.PendingSecretEncrypted)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	step, valid := mfa.VerifyStep(secret, input.Code, server.now())
	if !valid {
		_ = server.security.RecordAuthChallengeFailure(request.Context(), challenge.ID)
		writeError(writer, http.StatusUnauthorized, "mfa_code_invalid", "El código no es válido o ya expiró.")
		return
	}
	recoveryCodes, recoveryHashes, err := mfa.GenerateRecoveryCodes()
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	proof := identity.MFAProof{Challenge: challenge, Step: step, RecoveryHashes: recoveryHashes}
	memberships, err := server.store.Memberships(request.Context(), challenge.User.ID)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	server.createSessionResponse(writer, request, challenge.User, memberships, &proof, map[string]any{"recoveryCodes": recoveryCodes})
}

func (server *Server) verifyMFA(writer http.ResponseWriter, request *http.Request) {
	if server.security == nil {
		server.internalError(writer, request, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if err := decodeJSON(writer, request, &input); err != nil || !identity.ValidSecret(input.Challenge) {
		server.invalidMFAChallenge(writer)
		return
	}
	challenge, err := server.security.AuthChallengeByToken(request.Context(), input.Challenge, "mfa_verify")
	if err != nil || !challenge.User.MFAEnabled || len(challenge.MFASecretEncrypted) == 0 {
		server.invalidMFAChallenge(writer)
		return
	}
	if !server.limiter.admit(writer, request, "mfa:"+challenge.User.ID, tooManyAttempts) {
		return
	}
	secret, err := server.mfaEncryptor.Decrypt(challenge.MFASecretEncrypted)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	step, validTOTP := mfa.VerifyStep(secret, input.Code, server.now())
	proof := identity.MFAProof{Challenge: challenge, Step: step}
	if !validTOTP {
		if strings.TrimSpace(input.Code) == "" {
			_ = server.security.RecordAuthChallengeFailure(request.Context(), challenge.ID)
			writeError(writer, http.StatusUnauthorized, "mfa_code_invalid", "El código no es válido, ya fue utilizado o expiró.")
			return
		}
		proof.RecoveryHash = mfa.HashRecoveryCode(input.Code)
	}
	memberships, err := server.store.Memberships(request.Context(), challenge.User.ID)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	server.createSessionResponse(writer, request, challenge.User, memberships, &proof, nil)
}

func (server *Server) requestPasswordReset(writer http.ResponseWriter, request *http.Request) {
	startedAt := time.Now()
	defer func() {
		if remaining := 350*time.Millisecond - time.Since(startedAt); remaining > 0 {
			time.Sleep(remaining)
		}
	}()
	var input struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "La solicitud no tiene un formato válido.")
		return
	}
	response := map[string]any{"status": "accepted"}
	clientKey := clientIP(request)
	email := strings.ToLower(strings.TrimSpace(input.Email))
	allowed, err := server.resetLimiter.allow(request.Context(), clientKey)
	if allowed && email != "" && len(email) <= 320 {
		allowed, err = server.resetLimiter.allow(request.Context(), accountKey(email))
	} else {
		allowed = false
	}
	if err != nil {
		writeAttemptsUnavailable(writer)
		return
	}
	if !allowed || server.security == nil {
		writeJSON(writer, http.StatusAccepted, response)
		return
	}
	user, err := server.store.FindUserByEmail(request.Context(), email)
	if err == nil && user.Status == "active" && user.PasswordHash != "" {
		token, tokenHash, tokenErr := identity.NewSecret()
		if tokenErr != nil {
			server.internalError(writer, request, tokenErr)
			return
		}
		if err := server.security.CreatePasswordReset(request.Context(), user, tokenHash, server.now().UTC().Add(30*time.Minute)); err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				writeJSON(writer, http.StatusAccepted, response)
				return
			}
			server.internalError(writer, request, err)
			return
		}
		resetURL := strings.TrimRight(server.config.PasswordResetBaseURL, "/") + "/restablecer#token=" + url.QueryEscape(token)
		if server.config.ResetMailer != nil {
			// Delivery outlives the HTTP response but has its own deadline.
			go func(parent context.Context, recipient, link, requestID string) {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
				defer cancel()
				if err := server.config.ResetMailer.SendPasswordReset(ctx, recipient, link); err != nil {
					server.logger.Error("password reset delivery failed", "request_id", requestID)
				}
			}(request.Context(), user.Email, resetURL, request.Header.Get(requestIDHeader))
		}
		if server.config.ExposeDevelopmentTokens {
			response["developmentResetToken"] = token
		}
	}
	writeJSON(writer, http.StatusAccepted, response)
}

func (server *Server) confirmPasswordReset(writer http.ResponseWriter, request *http.Request) {
	if server.security == nil {
		server.internalError(writer, request, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		Token       string `json:"token"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(writer, request, &input); err != nil || !identity.ValidSecret(input.Token) {
		writeError(writer, http.StatusBadRequest, "reset_invalid", "El enlace no es válido o ya expiró.")
		return
	}
	passwordHash, err := server.hashPassword(input.NewPassword)
	if err != nil {
		server.writePasswordPolicyError(writer, err)
		return
	}
	userID, err := server.security.ResetPassword(request.Context(), input.Token, passwordHash)
	if err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			writeError(writer, http.StatusBadRequest, "reset_invalid", "El enlace no es válido o ya expiró.")
			return
		}
		server.internalError(writer, request, err)
		return
	}
	server.live.publish(realtime.User, userID)
	server.clearAuthCookies(writer)
	writeJSON(writer, http.StatusOK, map[string]string{"status": "password_reset"})
}

func (server *Server) renewSession(w http.ResponseWriter, r *http.Request) {
	if server.security == nil {
		server.internalError(w, r, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		CurrentPassword string `json:"currentPassword"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, 400, "invalid_request", "Revisa los datos de la solicitud.")
		return
	}
	if err := server.reauthenticate(r, input.CurrentPassword); err != nil {
		if !writeReauthError(w, err) {
			server.internalError(w, r, err)
		}
		return
	}
	sessionToken, tokenHash, err := identity.NewSecret()
	if err != nil {
		server.internalError(w, r, err)
		return
	}
	csrfToken, csrfHash, err := identity.NewSecret()
	if err != nil {
		server.internalError(w, r, err)
		return
	}
	expiry, err := server.security.RenewSession(r.Context(), sessionFromContext(r.Context()), tokenHash, csrfHash, server.config.SessionTTL)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		writeError(w, 401, "unauthorized", "La sesión cambió o venció. Vuelve a entrar.")
	case errors.Is(err, identity.ErrConflict):
		writeError(w, 409, "session_limit", "Esta sesión alcanzó su duración máxima. Para continuar después del vencimiento, vuelve a iniciar sesión.")
	case err != nil:
		server.internalError(w, r, err)
	default:
		server.live.publish(realtime.Session, sessionFromContext(r.Context()).ID)
		server.setAuthCookies(w, sessionToken, csrfToken, expiry)
		writeJSON(w, 200, map[string]any{"expiresAt": expiry})
	}
}

func (server *Server) changePassword(writer http.ResponseWriter, request *http.Request) {
	if server.security == nil {
		server.internalError(writer, request, errors.New("security store is unavailable"))
		return
	}
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(writer, request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "La solicitud no tiene un formato válido.")
		return
	}
	session := sessionFromContext(request.Context())
	if err := server.reauthenticate(request, input.CurrentPassword); err != nil {
		if !writeReauthError(writer, err) {
			server.internalError(writer, request, err)
		}
		return
	}
	same, err := server.verifyPassword(input.NewPassword, session.User.PasswordHash)
	if err != nil {
		server.internalError(writer, request, err)
		return
	}
	if same {
		writeError(writer, http.StatusBadRequest, "password_reused", "La nueva contraseña debe ser diferente de la actual.")
		return
	}
	passwordHash, err := server.hashPassword(input.NewPassword)
	if err != nil {
		server.writePasswordPolicyError(writer, err)
		return
	}
	if err := server.security.ChangePassword(request.Context(), session.User, passwordHash); err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			server.clearAuthCookies(writer)
			server.invalidCredentials(writer)
			return
		}
		server.internalError(writer, request, err)
		return
	}
	server.live.publish(realtime.User, session.User.ID)
	server.clearAuthCookies(writer)
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) invalidMFAChallenge(writer http.ResponseWriter) {
	writeError(writer, http.StatusUnauthorized, "mfa_challenge_invalid", "La verificación expiró. Inicia sesión nuevamente.")
}

func (server *Server) writePasswordPolicyError(writer http.ResponseWriter, err error) {
	if errors.Is(err, errPasswordBusy) {
		writePasswordBusy(writer)
		return
	}
	if errors.Is(err, password.ErrCommonPassword) {
		writeError(writer, http.StatusBadRequest, "password_common", "Elige una contraseña menos común.")
		return
	}
	writeError(writer, http.StatusBadRequest, "password_weak", "Usa al menos 15 caracteres y evita contraseñas conocidas.")
}

func (server *Server) writeSecurityError(writer http.ResponseWriter, request *http.Request, err error) {
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrConflict) {
		server.invalidMFAChallenge(writer)
		return
	}
	server.internalError(writer, request, err)
}
