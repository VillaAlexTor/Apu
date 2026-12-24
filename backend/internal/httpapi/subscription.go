package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
	"github.com/go-chi/chi/v5"
)

type subscriptionStore interface {
	Get(context.Context, subscription.Actor) (subscription.Snapshot, error)
	Change(context.Context, subscription.Actor, subscription.Change) (subscription.Snapshot, error)
	Simulate(context.Context, subscription.Actor, subscription.Payment) (subscription.Snapshot, error)
}

type subscriptionEndpoint func(http.ResponseWriter, *http.Request, subscription.Actor) (subscription.Snapshot, error)

func (server *Server) subscriptionHandler(platform bool, endpoint subscriptionEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID := chi.URLParam(r, "tenantID")
		if !uuidPattern.MatchString(tenantID) {
			writeSubscriptionError(w, subscription.ErrInvalid)
			return
		}
		session := sessionFromContext(r.Context())
		actor := subscription.Actor{TenantID: tenantID, UserID: session.User.ID}
		if platform && session.User.PlatformRole != nil && *session.User.PlatformRole == "platform_admin" {
			actor.Role = "platform_admin"
		} else if !platform && session.User.PlatformRole == nil {
			for _, m := range session.Memberships {
				if strings.EqualFold(m.TenantID, tenantID) && (m.Role == "tenant_owner" ||
					(r.Method == http.MethodGet && m.Role == "tenant_admin")) {
					actor.Role = m.Role
					break
				}
			}
		}
		if actor.Role == "" || !session.MFAVerified {
			writeSubscriptionError(w, subscription.ErrForbidden)
			return
		}
		result, err := endpoint(w, r, actor)
		if err != nil {
			if !writeSubscriptionError(w, err) {
				server.internalError(w, r, err)
			}
			return
		}
		if r.Method != http.MethodGet {
			server.live.publish(realtime.Tenant, tenantID)
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func (server *Server) getSubscription(_ http.ResponseWriter, r *http.Request, actor subscription.Actor) (subscription.Snapshot, error) {
	return server.subscriptions.Get(r.Context(), actor)
}

func (server *Server) manageSubscription(w http.ResponseWriter, r *http.Request, actor subscription.Actor) (subscription.Snapshot, error) {
	var input struct {
		subscription.Change
		CurrentPassword string `json:"currentPassword"`
	}
	if err := decodeJSON(w, r, &input); err != nil || !oneOf(input.Action, "change_plan", "pause", "resume") {
		return subscription.Snapshot{}, subscription.ErrInvalid
	}
	if err := server.reauthenticate(r, input.CurrentPassword); err != nil {
		return subscription.Snapshot{}, err
	}
	return server.subscriptions.Change(r.Context(), actor, input.Change)
}

func (server *Server) cancelSubscription(w http.ResponseWriter, r *http.Request, actor subscription.Actor) (subscription.Snapshot, error) {
	var input struct {
		Version         int64  `json:"version"`
		CurrentPassword string `json:"currentPassword"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return subscription.Snapshot{}, subscription.ErrInvalid
	}
	if err := server.reauthenticate(r, input.CurrentPassword); err != nil {
		return subscription.Snapshot{}, err
	}
	return server.subscriptions.Change(r.Context(), actor, subscription.Change{Version: input.Version, Action: "cancel"})
}

func (server *Server) simulatePayment(w http.ResponseWriter, r *http.Request, actor subscription.Actor) (subscription.Snapshot, error) {
	var input struct {
		subscription.Payment
		CurrentPassword string `json:"currentPassword"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return subscription.Snapshot{}, subscription.ErrInvalid
	}
	if err := server.reauthenticate(r, input.CurrentPassword); err != nil {
		return subscription.Snapshot{}, err
	}
	return server.subscriptions.Simulate(r.Context(), actor, input.Payment)
}

func writeSubscriptionError(w http.ResponseWriter, err error) bool {
	if writeReauthError(w, err) {
		return true
	}
	switch {
	case errors.Is(err, subscription.ErrInactive):
		writeError(w, 403, "subscription_inactive", "La suscripción no permite esta operación. Contacta con el propietario de la organización.")
	case errors.Is(err, subscription.ErrUserLimit):
		writeError(w, 409, "user_limit_reached", "El plan no admite más usuarios. Elige uno con mayor capacidad.")
	case errors.Is(err, subscription.ErrDeviceLimit):
		writeError(w, 409, "device_limit_reached", "El plan no admite más dispositivos. Desvincula uno o solicita más capacidad.")
	case errors.Is(err, subscription.ErrGeofenceLimit):
		writeError(w, 409, "geofence_limit_reached", "Se alcanzó el límite de zonas del plan. Elimina una zona o solicita más capacidad.")
	case errors.Is(err, subscription.ErrFamilyLimit):
		writeError(w, 409, "family_limit_reached", "El plan no admite más familias. Elige uno con mayor capacidad.")
	case errors.Is(err, subscription.ErrNotFound):
		writeError(w, 404, "not_found", "El recurso solicitado no existe.")
	case errors.Is(err, subscription.ErrForbidden):
		writeError(w, 403, "forbidden", "No tienes permiso para gestionar esta suscripción.")
	case errors.Is(err, subscription.ErrInvalid):
		writeError(w, 400, "invalid_request", "Revisa los datos de la suscripción.")
	case errors.Is(err, subscription.ErrStale):
		writeError(w, 409, "subscription_changed", "La suscripción ha cambiado. Actualiza los datos antes de continuar.")
	case errors.Is(err, subscription.ErrState):
		writeError(w, 409, "invalid_transition", "El estado de la suscripción no permite este cambio.")
	case errors.Is(err, subscription.ErrEventConflict):
		writeError(w, 409, "event_conflict", "Ya existe un pago simulado con este identificador y otros datos.")
	default:
		return false
	}
	return true
}
