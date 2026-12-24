package realtime

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestNotificationPrivacyAndDelivery(t *testing.T) {
	makeBus := func(key byte) *Bus {
		aead, err := newCipher(bytes.Repeat([]byte{key}, 32))
		if err != nil {
			t.Fatal(err)
		}
		return &Bus{aead: aead, source: rand.Text(), seen: make(map[string]struct{})}
	}
	sender, receiver, other := makeBus(1), makeBus(1), makeBus(2)
	if sender.aead.NonceSize() != 0 {
		t.Fatal("notification cipher must manage its own nonces")
	}
	now := time.Now()
	event := Event{Kind: Location, ID: "33221100-0000-4000-8000-000000000001"}
	first, err := sender.seal(event, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := sender.seal(event, now)
	raw, decodeErr := base64.RawURLEncoding.DecodeString(first)
	if err != nil || decodeErr != nil || first == second || bytes.Contains(raw, []byte(event.ID)) || strings.Contains(first, event.ID) {
		t.Fatal("notification must be opaque and randomized")
	}
	if _, ok := sender.open(first, now); ok {
		t.Fatal("local echo accepted")
	}
	if _, ok := other.open(first, now); ok {
		t.Fatal("unrelated cluster accepted message")
	}
	for _, payload := range []string{"", event.ID, strings.Repeat("x", 300), first[:40] + "\n" + first[40:]} {
		if _, ok := receiver.open(payload, now); ok {
			t.Fatal("invalid envelope accepted")
		}
	}
	if _, ok := receiver.open(first, now.Add(61*time.Second)); ok {
		t.Fatal("expired notification accepted")
	}
	if _, ok := receiver.open(first, now.Add(-16*time.Second)); ok {
		t.Fatal("future notification accepted")
	}
	if got, ok := receiver.open(first, now); !ok || got != event {
		t.Fatal("expected matching notification")
	}
	if _, ok := receiver.open(first, now); ok {
		t.Fatal("duplicated notification accepted")
	}
	if _, ok := receiver.open(second, now); !ok {
		t.Fatal("new invalidation for the same target was lost")
	}
	for _, e := range []Event{{Kind: 0, ID: event.ID}, {Kind: 255, ID: event.ID}, {Kind: Location, ID: "not a uuid"}} {
		if _, err := sender.seal(e, now); err == nil {
			t.Fatal("unknown subject or event")
		}
	}
}
