package location

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"time"
)

// Scope is resolved from the device record, never from request JSON.
type Scope struct {
	TenantID, FamilyID, DeviceID, ConsentID string
}

type Record struct {
	EventID    string
	CapturedAt time.Time
	Ciphertext []byte
}

type Vault struct{ aead cipher.AEAD }

// NewGCMWithRandomNonce requires an empty nonce argument. The implementation
// generates a new 96-bit nonce for each call and prefixes it to the output.
// https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce
func (v *Vault) encrypt(data, aad []byte) ([]byte, error) {
	if v.aead.NonceSize() != 0 {
		return nil, ErrUnavailable
	}
	return v.aead.Seal(nil, nil, data, aad), nil // #nosec G407 -- NewGCMWithRandomNonce owns nonce generation.
}

func NewVault(key []byte) (*Vault, error) {
	if len(key) != 32 {
		return nil, ErrUnavailable
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrUnavailable
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Vault{aead}, nil
}

func (scope Scope) aad(r Record) ([]byte, error) {
	for _, id := range []string{scope.TenantID, scope.FamilyID, scope.DeviceID, scope.ConsentID, r.EventID} {
		if !uuid.MatchString(id) {
			return nil, ErrUnavailable
		}
	}
	if r.CapturedAt.IsZero() || r.CapturedAt.Nanosecond()%1000 != 0 {
		return nil, ErrUnavailable
	}
	return json.Marshal([7]string{"apu-location-v1", scope.TenantID, scope.FamilyID, scope.DeviceID, scope.ConsentID, r.EventID, r.CapturedAt.UTC().Format(time.RFC3339Nano)})
}

func (v *Vault) Seal(scope Scope, s Sample) (Record, error) {
	if !s.valid() {
		return Record{}, ErrInvalid
	}
	r := Record{EventID: s.EventID, CapturedAt: s.CapturedAt.UTC()}
	aad, err := scope.aad(r)
	if err != nil {
		return Record{}, ErrUnavailable
	}
	data, err := json.Marshal(s)
	if err != nil {
		return Record{}, ErrInvalid
	}
	r.Ciphertext, err = v.encrypt(data, aad)
	return r, err
}

func (v *Vault) Open(scope Scope, r Record) (Sample, error) {
	aad, err := scope.aad(r)
	if err != nil {
		return Sample{}, ErrUnavailable
	}
	data, err := v.aead.Open(nil, nil, r.Ciphertext, aad)
	var s Sample
	if err != nil || json.Unmarshal(data, &s) != nil || !s.valid() || s.EventID != r.EventID || !s.CapturedAt.Equal(r.CapturedAt) {
		return Sample{}, ErrUnavailable
	}
	return s, nil
}
