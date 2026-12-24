package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/go-chi/chi/v5"
)

type familyStore interface {
	List(context.Context, family.Actor) ([]family.Family, error)
	Get(context.Context, family.Actor, string) (family.Family, error)
	Create(context.Context, family.Actor, string, string) (family.Family, bool, error)
	Rename(context.Context, family.Actor, string, string) (family.Family, error)
	Guardians(context.Context, family.Actor, string) ([]family.Guardian, error)
	SetGuardian(context.Context, family.Actor, string, string, bool) error
}

var (
	uuidPattern             = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	familyKeyPattern        = regexp.MustCompile(`^[a-zA-Z0-9._-]{8,128}$`)
	errInvalidFamilyRequest = errors.New("invalid family request")
)

func (server *Server) familyRoutes(router chi.Router) {
	router.Get("/families", server.familyHandler(family.ViewFamilies, server.listFamilies))
	router.Get("/families/{familyID}", server.familyHandler(family.ViewFamilies, server.getFamily))
	router.Get("/guardians", server.familyHandler(family.ManageFamilies, server.listGuardians))
	router.Get("/families/{familyID}/guardians", server.familyHandler(family.ManageFamilies, server.listGuardians))
	router.Group(func(router chi.Router) {
		router.Use(server.requireCSRF)
		router.Post("/families", server.familyHandler(family.ManageFamilies, server.createFamily))
		router.Patch("/families/{familyID}", server.familyHandler(family.ManageFamilies, server.renameFamily))
		const link = "/families/{familyID}/guardians/{userID}"
		router.Put(link, server.familyHandler(family.ManageFamilies, server.setGuardian))
		router.Delete(link, server.familyHandler(family.ManageFamilies, server.setGuardian))
	})
}

type familyEndpoint func(http.ResponseWriter, *http.Request, family.Actor) error

func (server *Server) familyHandler(permission family.Permission, endpoint familyEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, err := familyActor(r, permission)
		if err == nil {
			err = endpoint(w, r, actor)
		}
		switch {
		case err == nil || writeSubscriptionError(w, err):
			return
		case errors.Is(err, errInvalidFamilyRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", "La solicitud no tiene un formato válido.")
		case errors.Is(err, family.ErrInvalidName):
			writeError(w, http.StatusBadRequest, "invalid_family_name", "Escribe un nombre de familia de 1 a 160 caracteres.")
		case errors.Is(err, family.ErrForbidden):
			writeError(w, http.StatusForbidden, "forbidden", "No tienes permiso para realizar esta operación.")
		case errors.Is(err, family.ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "El recurso solicitado no existe.")
		case errors.Is(err, family.ErrKeyConflict):
			writeError(w, http.StatusConflict, "idempotency_conflict", "La clave de reintento se utilizó con otros datos.")
		default:
			server.internalError(w, r, err)
		}
	}
}

func familyActor(r *http.Request, permission family.Permission) (family.Actor, error) {
	tenantID := chi.URLParam(r, "tenantID")
	if !uuidPattern.MatchString(tenantID) {
		return family.Actor{}, errInvalidFamilyRequest
	}
	for _, param := range []string{"familyID", "userID", "pairingID", "deviceID"} {
		if id := chi.URLParam(r, param); id != "" && !uuidPattern.MatchString(id) {
			return family.Actor{}, errInvalidFamilyRequest
		}
	}

	session := sessionFromContext(r.Context())
	if session.User.PlatformRole != nil {
		return family.Actor{}, family.ErrForbidden
	}
	for _, membership := range session.Memberships {
		if strings.EqualFold(membership.TenantID, tenantID) {
			actor := family.Actor{UserID: session.User.ID, TenantID: membership.TenantID, Role: membership.Role}
			if actor.Allows(permission) {
				return actor, nil
			}
		}
	}
	return family.Actor{}, family.ErrForbidden
}

func (server *Server) listFamilies(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	items, err := server.families.List(r.Context(), actor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (server *Server) getFamily(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	item, err := server.families.Get(r.Context(), actor, chi.URLParam(r, "familyID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, item)
	return nil
}

func readFamilyName(w http.ResponseWriter, r *http.Request) (string, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return "", errInvalidFamilyRequest
	}
	return family.NormalizeName(input.Name)
}

func (server *Server) createFamily(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	name, err := readFamilyName(w, r)
	if err != nil {
		return err
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) > 1 || (len(keys) == 1 && !familyKeyPattern.MatchString(keys[0])) {
		return errInvalidFamilyRequest
	}
	item, created, err := server.families.Create(r.Context(), actor, name, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, item)
	return nil
}

func (server *Server) renameFamily(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	name, err := readFamilyName(w, r)
	if err != nil {
		return err
	}
	item, err := server.families.Rename(r.Context(), actor, chi.URLParam(r, "familyID"), name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, item)
	return nil
}

func (server *Server) listGuardians(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	items, err := server.families.Guardians(r.Context(), actor, chi.URLParam(r, "familyID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (server *Server) setGuardian(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if r.ContentLength != 0 {
		return errInvalidFamilyRequest
	}
	if err := server.families.SetGuardian(r.Context(), actor, chi.URLParam(r, "familyID"), chi.URLParam(r, "userID"), r.Method == http.MethodPut); err != nil {
		return err
	}
	server.live.publish(realtime.Family, chi.URLParam(r, "familyID"))
	w.WriteHeader(http.StatusNoContent)
	return nil
}
