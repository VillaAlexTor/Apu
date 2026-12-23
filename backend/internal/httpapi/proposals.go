package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/go-chi/chi/v5"
)

func (s *Server) panelProposal(w http.ResponseWriter, r *http.Request, a family.Actor) error {
	if s.config.Reports == nil {
		return family.ErrNotFound
	}
	if r.URL.RawQuery != "" || len(r.Header.Values("Content-Encoding")) != 0 {
		return errInvalidFamilyRequest
	}
	if !s.deviceLimiter.allow("timing-panel:" + a.UserID) {
		w.Header().Set("Retry-After", "300")
		writeError(w, 429, "rate_limited", "Espera cinco minutos antes de volver a intentarlo.")
		return nil
	}
	var change *device.Proposal
	switch r.Method {
	case http.MethodPost:
		var input struct {
			Code     string `json:"code"`
			Revision int64  `json:"revision"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 512)
		if decodeJSON(w, r, &input) != nil || input.Code == "" || input.Revision <= 0 {
			return errInvalidFamilyRequest
		}
		change = &device.Proposal{Code: input.Code, Revision: input.Revision}
	case http.MethodDelete:
		value := chi.URLParam(r, "revision")
		revision, err := strconv.ParseInt(value, 10, 64)
		if err != nil || revision <= 0 || strconv.FormatInt(revision, 10) != value || r.ContentLength != 0 {
			return errInvalidFamilyRequest
		}
		change = &device.Proposal{Revision: revision}
	case http.MethodGet:
		if r.ContentLength != 0 {
			return errInvalidFamilyRequest
		}
	default:
		return errInvalidFamilyRequest
	}
	id := strings.ToLower(chi.URLParam(r, "deviceID"))
	proposal, err := s.config.Reports.PanelProposal(r.Context(), a, strings.ToLower(chi.URLParam(r, "familyID")), id, change)
	switch {
	case errors.Is(err, device.ErrUsage):
		return errInvalidFamilyRequest
	case errors.Is(err, device.ErrConflict):
		writeError(w, 409, "proposal_changed", "La propuesta cambió. Actualízala antes de continuar.")
	case err != nil:
		return err
	default:
		writeJSON(w, 200, proposal)
	}
	return nil
}

func (s *Server) reviewProposal(w http.ResponseWriter, r *http.Request) {
	if s.config.Reports == nil {
		writeError(w, 403, "usage_unavailable", "Las propuestas no están disponibles.")
		return
	}
	if !s.deviceLimiter.allow("timing-review:" + remoteIP(r.RemoteAddr)) {
		w.Header().Set("Retry-After", "300")
		writeError(w, 429, "rate_limited", "Espera cinco minutos antes de volver a intentarlo.")
		return
	}
	id := strings.ToLower(chi.URLParam(r, "deviceID"))
	var proof device.Proof
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !uuidPattern.MatchString(id) || r.URL.RawQuery != "" || len(r.Header.Values("Content-Encoding")) != 0 || decodeJSON(w, r, &proof) != nil {
		writeError(w, 400, "invalid_request", "Revisa la solicitud.")
		return
	}
	result, err := s.config.Reports.ReviewProposal(r.Context(), id, proof)
	switch {
	case err == nil:
		writeJSON(w, 200, result)
	case errors.Is(err, device.ErrProof):
		writeError(w, 401, "invalid_device_proof", "No se pudo verificar el dispositivo.")
	case writeSubscriptionError(w, err):
	default:
		s.internalError(w, r, err)
	}
}
