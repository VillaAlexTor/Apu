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

func (s *Server) usageHistory(w http.ResponseWriter, r *http.Request, a family.Actor) error {
	if s.config.Reports == nil {
		return family.ErrNotFound
	}
	id := strings.ToLower(chi.URLParam(r, "deviceID"))
	if r.URL.RawQuery != "" || !uuidPattern.MatchString(id) {
		return errInvalidFamilyRequest
	}
	if !s.deviceLimiter.allow("usage-read:" + a.UserID) {
		writeError(w, 429, "rate_limited", "Espera unos minutos antes de consultar otro informe.")
		return nil
	}
	page, err := s.config.Reports.History(r.Context(), a, strings.ToLower(chi.URLParam(r, "familyID")), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, page)
	return nil
}

func (s *Server) phoneUsage(erase bool) http.HandlerFunc {
	prefix := "usage-share:"
	if erase {
		prefix = "usage-erase:"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.deviceLimiter.allow(prefix + remoteIP(r.RemoteAddr)) {
			w.Header().Set("Retry-After", "300")
			writeError(w, 429, "rate_limited", "Espera cinco minutos para volver a intentarlo.")
			return
		}
		id := strings.ToLower(chi.URLParam(r, "deviceID"))
		rev := singleHeader(r, "X-APU-Revision")
		revision, err := strconv.ParseInt(rev, 10, 64)
		switch {
		case err != nil || revision <= 0 || rev != strconv.FormatInt(revision, 10) || !uuidPattern.MatchString(id) || r.URL.RawQuery != "" || len(r.Header.Values("Content-Encoding")) != 0:
			err = errInvalidFamilyRequest
		case erase:
			var proof device.Proof
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if decodeJSON(w, r, &proof) != nil {
				err = errInvalidFamilyRequest
			} else {
				err = s.devices.EraseReports(r.Context(), id, revision, proof)
			}
		case s.config.Reports == nil:
			writeError(w, 403, "usage_unavailable", "El envío de informes no está habilitado.")
			return
		default:
			var rid string
			var raw []byte
			var proof device.Proof
			rid, raw, proof, err = signedBody(w, r, device.MaxUsageBody)
			if err == nil {
				err = s.config.Reports.Share(r.Context(), id, rid, revision, raw, proof)
			}
		}
		var tooLarge *http.MaxBytesError
		switch {
		case err == nil:
			s.live.invalidate(usageTopic, id, "")
			w.WriteHeader(http.StatusNoContent)
		case errors.As(err, &tooLarge):
			writeError(w, 413, "payload_too_large", "El informe supera el tamaño permitido.")
		case errors.Is(err, device.ErrProof):
			writeError(w, 401, "invalid_device_proof", "No se pudo verificar el dispositivo.")
		case errors.Is(err, errInvalidFamilyRequest), errors.Is(err, device.ErrUsage):
			writeError(w, 400, "invalid_request", "Revisa los datos del informe y la hora del teléfono.")
		case errors.Is(err, device.ErrConflict):
			writeError(w, 409, "usage_changed", "El informe cambió. Actualiza el vínculo y vuelve a revisarlo.")
		case writeSubscriptionError(w, err):
		default:
			s.internalError(w, r, err)
		}
	}
}
