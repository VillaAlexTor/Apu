package httpapi

import (
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/device"
	"github.com/VillaAlexTor/Apu/backend/internal/family"
	"github.com/VillaAlexTor/Apu/backend/internal/location"
	"github.com/go-chi/chi/v5"
)

func disableLocation(d *device.Device) {
	if d.Location == nil {
		return
	}
	if d.Location.ID == "" {
		d.Location = nil
		return
	}
	d.Location.State = "paused"
	d.Modules = []string{}
}

func (s *Server) locationRoutes(r chi.Router) {
	const devicePath = "/families/{familyID}/devices/{deviceID}"
	r.With(s.requireCSRF).Post(devicePath+"/location-consents", s.familyHandler(family.ViewFamilies, s.manageLocation))
	r.With(s.requireCSRF).Delete(devicePath+"/location-consents/{consentID}", s.familyHandler(family.ViewFamilies, s.manageLocation))
	r.Get(devicePath+"/locations", s.familyHandler(family.ViewFamilies, s.locationHistory))
	r.Get(devicePath+"/locations/events", s.familyHandler(family.ViewFamilies, s.watchLocation))
	r.With(s.requireCSRF).Post(devicePath+"/geofences", s.familyHandler(family.ViewFamilies, s.manageZone))
	r.With(s.requireCSRF).Delete(devicePath+"/location-consents/{consentID}/geofences/{zoneID}", s.familyHandler(family.ViewFamilies, s.manageZone))
}

func (s *Server) manageZone(w http.ResponseWriter, r *http.Request, a family.Actor) error {
	if s.config.Locations == nil {
		return family.ErrNotFound
	}
	familyID, id := strings.ToLower(chi.URLParam(r, "familyID")), strings.ToLower(chi.URLParam(r, "deviceID"))
	if r.Method == http.MethodDelete {
		if r.ContentLength != 0 {
			return errInvalidFamilyRequest
		}
		err := s.config.Locations.DeleteZone(r.Context(), a, familyID, id, chi.URLParam(r, "consentID"), chi.URLParam(r, "zoneID"))
		if errors.Is(err, location.ErrInvalid) {
			return errInvalidFamilyRequest
		}
		if err != nil {
			return err
		}
		s.live.invalidate(locationTopic, id, "")
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	var input device.NewZone
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if decodeJSON(w, r, &input) != nil {
		return errInvalidFamilyRequest
	}
	input.Name = strings.TrimSpace(input.Name)
	fence, err := s.config.Locations.CreateZone(r.Context(), a, familyID, id, input)
	if errors.Is(err, location.ErrInvalid) {
		return errInvalidFamilyRequest
	}
	if err != nil {
		return err
	}
	s.live.invalidate(locationTopic, id, "")
	writeJSON(w, http.StatusCreated, fence)
	return nil
}

func (s *Server) manageLocation(w http.ResponseWriter, r *http.Request, a family.Actor) error {
	if r.ContentLength != 0 {
		return errInvalidFamilyRequest
	}
	familyID, id := strings.ToLower(chi.URLParam(r, "familyID")), strings.ToLower(chi.URLParam(r, "deviceID"))
	if r.Method == http.MethodDelete {
		consent := strings.ToLower(chi.URLParam(r, "consentID"))
		if !uuidPattern.MatchString(consent) {
			return errInvalidFamilyRequest
		}
		if err := s.devices.Stop(r.Context(), a, familyID, id, consent); err != nil {
			return err
		}
		s.live.invalidate(locationTopic, id, "")
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if s.config.Locations == nil {
		return family.ErrNotFound
	}
	if !s.pairingLimiter.allow("location:" + a.UserID) {
		writeError(w, 429, "rate_limited", "Espera unos minutos antes de solicitar otra ubicación.")
		return nil
	}
	cid, err := s.config.Locations.Request(r.Context(), a, familyID, id)
	if errors.Is(err, device.ErrConflict) {
		writeError(w, 409, "location_requested", "Ya hay una solicitud o una autorización de ubicación. Actualiza la lista.")
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, 201, device.LocationStatus{ID: cid, Version: device.LocationVersion, State: "pending"})
	return nil
}

func historyParams(query string) (*device.Cursor, int, string, error) {
	q, err := url.ParseQuery(query)
	if err != nil {
		return nil, 0, "", errInvalidFamilyRequest
	}
	for key, values := range q {
		if len(values) != 1 || values[0] == "" || (key != "limit" && key != "before" && key != "event_id" && key != "day") {
			return nil, 0, "", errInvalidFamilyRequest
		}
	}
	limit := 30
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return nil, 0, "", errInvalidFamilyRequest
		}
	}
	if !q.Has("before") && !q.Has("event_id") {
		return nil, limit, q.Get("day"), nil
	}
	at, err := time.Parse(time.RFC3339Nano, q.Get("before"))
	eid := strings.ToLower(q.Get("event_id"))
	if err != nil || at.IsZero() || !strings.HasSuffix(q.Get("before"), "Z") || !uuidPattern.MatchString(eid) {
		return nil, 0, "", errInvalidFamilyRequest
	}
	return &device.Cursor{CapturedAt: at, EventID: eid}, limit, q.Get("day"), nil
}

func (s *Server) locationHistory(w http.ResponseWriter, r *http.Request, a family.Actor) error {
	if s.config.Locations == nil {
		return family.ErrNotFound
	}
	before, limit, day, err := historyParams(r.URL.RawQuery)
	if err != nil {
		return err
	}
	if !s.deviceLimiter.allow("history:" + a.UserID) {
		writeError(w, 429, "rate_limited", "Espera unos minutos antes de volver a consultar el historial.")
		return nil
	}
	page, err := s.config.Locations.HistoryOnDay(r.Context(), a, strings.ToLower(chi.URLParam(r, "familyID")), strings.ToLower(chi.URLParam(r, "deviceID")), before, limit, day)
	if errors.Is(err, location.ErrInvalid) {
		return errInvalidFamilyRequest
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, page)
	return nil
}

func singleHeader(r *http.Request, key string) string {
	values := r.Header.Values(key)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func signedBody(w http.ResponseWriter, r *http.Request, limit int64) (string, []byte, device.Proof, error) {
	batch := singleHeader(r, "Idempotency-Key")
	nonce := singleHeader(r, "X-APU-Nonce")
	ts, err := strconv.ParseInt(singleHeader(r, "X-APU-Timestamp"), 10, 64)
	if err != nil || !uuidPattern.MatchString(nonce) || !uuidPattern.MatchString(batch) {
		return "", nil, device.Proof{}, errInvalidFamilyRequest
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(singleHeader(r, "X-APU-Signature"))
	if err != nil || len(signature) > 80 || len(signature) == 0 {
		return "", nil, device.Proof{}, errInvalidFamilyRequest
	}
	media, _, err := mime.ParseMediaType(singleHeader(r, "Content-Type"))
	if err != nil || media != "application/json" || r.Header.Get("Content-Encoding") != "" {
		return "", nil, device.Proof{}, errInvalidFamilyRequest
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return "", nil, device.Proof{}, err
	}
	return batch, b, device.Proof{Timestamp: ts, Nonce: nonce, Signature: signature}, nil
}

func (s *Server) locationUpload(w http.ResponseWriter, r *http.Request, id string) error {
	consent := singleHeader(r, "X-APU-Consent")
	if !uuidPattern.MatchString(consent) {
		return errInvalidFamilyRequest
	}
	batch, raw, proof, err := signedBody(w, r, location.MaxBodyBytes)
	if err != nil {
		return err
	}
	return s.config.Locations.Ingest(r.Context(), id, consent, batch, raw, proof)
}

func (s *Server) phoneLocation(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := strings.ToLower(chi.URLParam(r, "deviceID"))
		if !s.deviceLimiter.allow("phone-" + action + ":" + remoteIP(r.RemoteAddr)) {
			w.Header().Set("Retry-After", "300")
			writeError(w, 429, "rate_limited", "Espera cinco minutos para volver a intentarlo.")
			return
		}
		var err error
		switch {
		case !uuidPattern.MatchString(id) || r.URL.RawQuery != "":
			err = errInvalidFamilyRequest
		case s.config.Locations == nil && action != "withdraw":
			err = location.ErrUnavailable
		case action == "upload":
			err = s.locationUpload(w, r, id)
		default:
			consent := strings.ToLower(chi.URLParam(r, "consentID"))
			var input struct {
				device.Proof
				Geofences bool `json:"geofences"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if !uuidPattern.MatchString(consent) || decodeJSON(w, r, &input) != nil || (input.Geofences && action != "grant") {
				err = errInvalidFamilyRequest
			} else if input.Geofences {
				err = s.devices.GrantWithZones(r.Context(), id, consent, input.Proof)
			} else {
				err = s.devices.Decide(r.Context(), id, consent, action == "grant", input.Proof)
			}
		}
		var tooLarge *http.MaxBytesError
		switch {
		case err == nil:
			s.live.invalidate(locationTopic, id, "")
			if action == "upload" {
				w.WriteHeader(http.StatusAccepted)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case errors.As(err, &tooLarge):
			writeError(w, 413, "payload_too_large", "El lote supera el tamaño permitido.")
		case errors.Is(err, device.ErrProof):
			writeError(w, 401, "invalid_device_proof", "No se pudo verificar el dispositivo.")
		case errors.Is(err, errInvalidFamilyRequest), errors.Is(err, location.ErrInvalid):
			writeError(w, 400, "invalid_request", "Revisa los campos y la hora del teléfono.")
		case errors.Is(err, location.ErrUnavailable):
			writeError(w, 403, "location_unavailable", "Comprueba el permiso de ubicación y el estado del vínculo.")
		case errors.Is(err, device.ErrConflict):
			writeError(w, 409, "idempotency_conflict", "El identificador ya corresponde a otros datos.")
		case writeSubscriptionError(w, err):
		default:
			s.internalError(w, r, err)
		}
	}
}
