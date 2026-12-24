// Package realtime relays invalidations between API processes. Neither the
// database notification nor the WebSocket is a source of authorization.
package realtime

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const channel = "apu_refresh_v1"

type Kind byte

const (
	Location Kind = iota + 1
	Usage
	Device
	Family
	User
	Tenant
	Session
)

type Event struct {
	Kind Kind
	ID   string
}
type envelope struct {
	Event
	Source string
	Sent   int64
}

func (e Event) valid() bool {
	var id pgtype.UUID
	return e.Kind >= Location && e.Kind <= Session && len(e.ID) == 36 && id.Scan(e.ID) == nil && id.String() == e.ID
}

// PostgreSQL notifications can be observed by other database roles. Bind
// each message to the protocol version and use randomized authenticated
// encryption, including for identifiers of the same device.
func newCipher(secret []byte) (cipher.AEAD, error) {
	if len(secret) != 32 {
		return nil, errors.New("missing realtime secret")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, "apu/websocket/refresh/v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (b *Bus) seal(e Event, now time.Time) (string, error) {
	if !e.valid() {
		return "", errors.New("invalid event")
	}
	data, err := json.Marshal(envelope{e, b.source, now.Unix()})
	if err != nil {
		return "", err
	}
	msg := b.aead.Seal(nil, nil, data, []byte(channel)) // #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce internally.
	return base64.RawURLEncoding.EncodeToString(msg), nil
}

// Only the listener goroutine accesses the bounded duplicate cache.
func (b *Bus) open(payload string, now time.Time) (Event, bool) {
	if len(payload) > 256 || len(payload) < 64 {
		return Event{}, false
	}
	if _, ok := b.seen[payload]; ok {
		return Event{}, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(payload)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != payload {
		return Event{}, false
	}
	data, err := b.aead.Open(nil, nil, raw, []byte(channel))
	if err != nil {
		return Event{}, false
	}
	var msg envelope
	if json.Unmarshal(data, &msg) != nil || !msg.valid() || len(msg.Source) != 26 || msg.Source == b.source ||
		msg.Sent < now.Unix()-60 || msg.Sent > now.Unix()+15 {
		return Event{}, false
	}
	delete(b.seen, b.recent[b.next])
	b.seen[payload] = struct{}{}
	b.recent[b.next] = payload
	b.next = (b.next + 1) % len(b.recent)
	return msg.Event, true
}
