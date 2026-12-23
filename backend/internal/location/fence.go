package location

import (
	"encoding/json"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Fence struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Radius    int     `json:"radius"`
}

func (f Fence) Valid() bool {
	return uuid.MatchString(f.ID) && f.Name != "" && strings.TrimSpace(f.Name) == f.Name && utf8.ValidString(f.Name) &&
		utf8.RuneCountInString(f.Name) <= 60 && strings.IndexFunc(f.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0 &&
		f.Latitude >= -90 && f.Latitude <= 90 && f.Longitude >= -180 && f.Longitude <= 180 && f.Radius >= 100 && f.Radius <= 5000
}

// Only a fix whose full accuracy circle is on one side of the boundary
// can establish a state or produce an entry/exit. The first fix sets a baseline.
func (f Fence) Classify(s Sample) (inside, confident bool) {
	if !f.Valid() || !s.valid() {
		return false, false
	}
	const rad = math.Pi / 180
	const earthMeters = 6371008.8
	a := math.Sin((s.Latitude - f.Latitude) * rad / 2)
	b := math.Sin((s.Longitude - f.Longitude) * rad / 2)
	h := a*a + math.Cos(f.Latitude*rad)*math.Cos(s.Latitude*rad)*b*b
	distance := 2 * earthMeters * math.Asin(math.Sqrt(min(1, max(0, h))))
	radius := float64(f.Radius)
	switch {
	case distance+s.Accuracy < radius:
		return true, true
	case distance-s.Accuracy > radius:
		return false, true
	default:
		return false, false
	}
}

func fenceAAD(scope Scope, id string) ([]byte, error) {
	for _, v := range []string{scope.TenantID, scope.FamilyID, scope.DeviceID, scope.ConsentID, id} {
		if !uuid.MatchString(v) {
			return nil, ErrUnavailable
		}
	}
	return json.Marshal([6]string{"apu-geofence-v1", scope.TenantID, scope.FamilyID, scope.DeviceID, scope.ConsentID, id})
}

func (v *Vault) SealFence(scope Scope, f Fence) ([]byte, error) {
	if !f.Valid() {
		return nil, ErrInvalid
	}
	aad, err := fenceAAD(scope, f.ID)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, ErrInvalid
	}
	return v.encrypt(data, aad)
}

func (v *Vault) OpenFence(scope Scope, id string, encrypted []byte) (Fence, error) {
	aad, err := fenceAAD(scope, id)
	if err != nil {
		return Fence{}, err
	}
	data, err := v.aead.Open(nil, nil, encrypted, aad)
	var fence Fence
	if err != nil || json.Unmarshal(data, &fence) != nil || fence.ID != id || !fence.Valid() {
		return Fence{}, ErrUnavailable
	}
	return fence, nil
}
