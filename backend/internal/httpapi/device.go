package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/go-chi/chi/v5"
)

type deviceStore interface {
	EraseReports(context.Context, string, int64, device.Proof) error
	GrantWithZones(context.Context, string, string, device.Proof) error
	Stop(context.Context, family.Actor, string, string, string) error
	Decide(context.Context, string, string, bool, device.Proof) error
	Pending(context.Context, family.Actor, string, string) (bool, error)
	Issue(context.Context, family.Actor, string) (device.Code, error)
	Cancel(context.Context, family.Actor, string, string) error
	Preview(context.Context, string) (device.Preview, error)
	Confirm(context.Context, device.Confirmation) (device.Device, error)
	List(context.Context, family.Actor, string) ([]device.Device, error)
	Revoke(context.Context, family.Actor, string, string) error
	Signed(context.Context, string, string, device.Proof) (device.Device, error)
}

func (server *Server) deviceRoutes(r chi.Router) {
	const codes = "/families/{familyID}/pairing-codes"
	const devices = "/families/{familyID}/devices"
	r.Get(devices+"/{deviceID}/usage", server.familyHandler(family.ViewFamilies, server.usageHistory))
	r.Get(devices+"/{deviceID}/usage/events", server.familyHandler(family.ViewFamilies, server.watchUsage))
	const proposal = devices + "/{deviceID}/usage/proposal"
	r.Get(proposal, server.familyHandler(family.ViewFamilies, server.panelProposal))
	r.With(server.requireCSRF).Post(proposal, server.familyHandler(family.ViewFamilies, server.panelProposal))
	r.With(server.requireCSRF).Delete(proposal+"/{revision}", server.familyHandler(family.ViewFamilies, server.panelProposal))
	r.Get(devices, server.familyHandler(family.ViewFamilies, server.listDevices))
	r.Get(codes+"/{pairingID}", server.familyHandler(family.ViewFamilies, server.checkCode))
	r.With(server.requireCSRF).Post(codes, server.familyHandler(family.ViewFamilies, server.issueCode))
	r.With(server.requireCSRF).Delete(codes+"/{pairingID}", server.familyHandler(family.ViewFamilies, server.cancelCode))
	r.With(server.requireCSRF).Post(devices+"/{deviceID}/revoke", server.familyHandler(family.ManageFamilies, server.revokeDevice))
}

func (server *Server) listDevices(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	items, err := server.devices.List(r.Context(), actor, chi.URLParam(r, "familyID"))
	if err != nil {
		return err
	}
	if server.config.Locations == nil {
		for i := range items {
			disableLocation(&items[i])
		}
	}
	if server.config.Reports != nil {
		for i := range items {
			items[i].Usage = &device.UsageStatus{Available: true}
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

func (server *Server) issueCode(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if r.ContentLength != 0 {
		return errInvalidFamilyRequest
	}
	if !server.pairingLimiter.allow("issue:" + actor.UserID) {
		writeError(w, 429, "rate_limited", "Espera unos minutos antes de generar otro código.")
		return nil
	}
	result, err := server.devices.Issue(r.Context(), actor, chi.URLParam(r, "familyID"))
	if err != nil {
		return err
	}
	writeJSON(w, 201, result)
	return nil
}

func (server *Server) checkCode(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	pending, err := server.devices.Pending(r.Context(), actor, chi.URLParam(r, "familyID"), chi.URLParam(r, "pairingID"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"pending": pending})
	return nil
}

func (server *Server) cancelCode(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	if r.ContentLength != 0 {
		return errInvalidFamilyRequest
	}
	if err := server.devices.Cancel(r.Context(), actor, chi.URLParam(r, "familyID"), chi.URLParam(r, "pairingID")); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (server *Server) revokeDevice(w http.ResponseWriter, r *http.Request, actor family.Actor) error {
	var input struct {
		CurrentPassword string `json:"currentPassword"`
	}
	if err := decodeJSON(w, r, &input); err != nil || input.CurrentPassword == "" {
		return errInvalidFamilyRequest
	}
	if err := server.reauthenticate(r, input.CurrentPassword); err != nil {
		return err
	}
	if err := server.devices.Revoke(r.Context(), actor, chi.URLParam(r, "familyID"), chi.URLParam(r, "deviceID")); err != nil {
		return err
	}
	server.live.notify(strings.ToLower(chi.URLParam(r, "deviceID")), "")
	w.WriteHeader(204)
	return nil
}

// Installations never rely on ambient browser cookies for authorization.
func (server *Server) installation(action string) http.HandlerFunc {
	// All code guesses share one budget. Neither guesses nor routine status
	// checks should exhaust the budget for withdrawing a device's consent.
	limiter, bucket := server.pairingLimiter, "pairing"
	if action == "status" || action == "disconnect" {
		limiter, bucket = server.deviceLimiter, action
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !limiter.allow(bucket + ":" + remoteIP(r.RemoteAddr)) {
			writeError(w, 429, "rate_limited", "Demasiados intentos. Espera cinco minutos.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		status := 200
		var result any
		var err error
		switch action {
		case "preview":
			var input struct {
				Code string `json:"code"`
			}
			if decodeJSON(w, r, &input) != nil {
				err = errInvalidFamilyRequest
				break
			}
			result, err = server.devices.Preview(r.Context(), input.Code)
		case "confirm":
			var input device.Confirmation
			if decodeJSON(w, r, &input) != nil {
				err = errInvalidFamilyRequest
				break
			}
			var linked device.Device
			linked, err = server.devices.Confirm(r.Context(), input)
			if err == nil && server.config.Reports != nil {
				linked.Usage = &device.UsageStatus{Available: true, Revision: 1}
			}
			result = linked
			status = 201
		case "status", "disconnect":
			id := strings.ToLower(chi.URLParam(r, "deviceID"))
			var proof device.Proof
			if !uuidPattern.MatchString(id) || decodeJSON(w, r, &proof) != nil {
				err = errInvalidFamilyRequest
				break
			}
			var signed device.Device
			signed, err = server.devices.Signed(r.Context(), id, action, proof)
			if signed.Usage != nil && server.config.Reports == nil {
				if signed.Usage.HasReports {
					signed.Usage.Available = false
				} else {
					signed.Usage = nil
				}
			}
			if server.config.Locations == nil {
				disableLocation(&signed)
			}
			result = signed
			if action == "disconnect" {
				if err == nil {
					server.live.notify(id, "")
				}
				status = 204
			}
		}
		switch {
		case err == nil:
			if status == 204 {
				w.WriteHeader(status)
			} else {
				writeJSON(w, status, result)
			}
		case errors.Is(err, device.ErrConsent):
			writeError(w, 400, "invalid_consent", "Confirma el vínculo y revisa los datos del dispositivo.")
		case errors.Is(err, device.ErrCode):
			writeError(w, 400, "invalid_pairing_code", "El código no es válido. Compruébalo o solicita uno nuevo.")
		case errors.Is(err, device.ErrProof):
			writeError(w, 401, "invalid_device_proof", "No se pudo verificar el dispositivo.")
		case errors.Is(err, device.ErrConflict):
			writeError(w, 409, "device_conflict", "Esta instalación ya está vinculada.")
		case errors.Is(err, errInvalidFamilyRequest):
			writeError(w, 400, "invalid_request", "Revisa el formato de la solicitud.")
		case writeSubscriptionError(w, err):
		default:
			server.internalError(w, r, err)
		}
	}
}
