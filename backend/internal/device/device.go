// Package device binds a visible installation to a family. Pairing grants no
// collection permissions. The installation proves possession of its own key.
package device

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const ConsentVersion = "pairing-v1"

var (
	ErrCode        = errors.New("invalid pairing code")
	ErrConsent     = errors.New("invalid pairing consent")
	ErrConflict    = errors.New("device already paired")
	ErrProof       = errors.New("invalid device proof")
	versionPattern = regexp.MustCompile("^[0-9A-Za-z][0-9A-Za-z._+-]{0,39}$")
	uuidPattern    = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	alphabet       = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
)

type Code struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Preview struct {
	PairingID      string    `json:"pairingId"`
	TenantName     string    `json:"tenantName"`
	FamilyName     string    `json:"familyName"`
	ConsentVersion string    `json:"consentVersion"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

type Confirmation struct {
	Code           string `json:"code"`
	PairingID      string `json:"pairingId"`
	Alias          string `json:"alias"`
	AppVersion     string `json:"appVersion"`
	PublicKey      []byte `json:"publicKey"`
	Signature      []byte `json:"signature"`
	ConsentVersion string `json:"consentVersion"`
	Accepted       bool   `json:"accepted"`
}

type Device struct {
	ID         string          `json:"id"`
	FamilyID   string          `json:"familyId"`
	FamilyName string          `json:"familyName,omitempty"`
	TenantName string          `json:"tenantName,omitempty"`
	Alias      string          `json:"alias"`
	AppVersion string          `json:"appVersion"`
	PairedAt   time.Time       `json:"pairedAt"`
	Modules    []string        `json:"modules"`
	Location   *LocationStatus `json:"location,omitempty"`
	Usage      *UsageStatus    `json:"usage,omitempty"`
}

type Proof struct {
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Signature []byte `json:"signature"`
}

func newCode() string {
	var raw [10]byte
	rand.Read(raw[:])
	s := alphabet.EncodeToString(raw[:])
	return s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:]
}

func normalize(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

// The first eight characters locate the pending row for counting failed attempts.
// Neither the lookup request nor its prefix appears in the database in cleartext.
func hashes(code string) (selector, full []byte, err error) {
	s := normalize(code)
	if len(s) != 16 {
		return nil, nil, ErrCode
	}
	// The base32 decoder skips CR and LF. Reject embedded line breaks
	// instead of accepting a shorter payload with a 16-byte representation.
	if raw, err := alphabet.DecodeString(s); err != nil || len(raw) != 10 {
		return nil, nil, ErrCode
	}
	a, b := sha256.Sum256([]byte(s[:8])), sha256.Sum256([]byte(s))
	return a[:], b[:], nil
}

func (p Preview) hash() []byte {
	sum := sha256.Sum256([]byte(strings.Join([]string{p.PairingID, p.TenantName, p.FamilyName, p.ConsentVersion}, "\x00")))
	return sum[:]
}

func (c Confirmation) valid() bool {
	return c.Accepted && c.ConsentVersion == ConsentVersion && uuidPattern.MatchString(c.PairingID) &&
		c.Alias != "" && c.Alias == strings.TrimSpace(c.Alias) && utf8.RuneCountInString(c.Alias) <= 80 &&
		strings.IndexFunc(c.Alias, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0 &&
		versionPattern.MatchString(c.AppVersion) &&
		len(c.PublicKey) <= 160 && len(c.Signature) <= 80
}

func validSignature(encoded, signature []byte, fields ...string) bool {
	key, err := x509.ParsePKIXPublicKey(encoded)
	if err != nil {
		return false
	}
	pub, ok := key.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return false
	}
	digest := sha256.Sum256([]byte(strings.Join(fields, "\n")))
	return ecdsa.VerifyASN1(pub, digest[:], signature)
}

func (c Confirmation) verified() bool {
	return validSignature(c.PublicKey, c.Signature, "apu-pair-v1", c.PairingID, normalize(c.Code), c.Alias, c.AppVersion, c.ConsentVersion)
}

func (p Proof) verified(key []byte, deviceID, action string, now time.Time) bool {
	return uuidPattern.MatchString(p.Nonce) && len(p.Signature) <= 80 &&
		p.Timestamp >= now.Unix()-300 && p.Timestamp <= now.Unix()+300 &&
		validSignature(key, p.Signature, "apu-device-v1", action, deviceID, strconv.FormatInt(p.Timestamp, 10), p.Nonce)
}
