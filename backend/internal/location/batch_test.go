package location

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

const point = `{"event_id":"11111111-1111-4111-8111-111111111111","captured_at":"2026-01-01T00:00:00Z","latitude":0,"longitude":0,"accuracy_m":3.5}`

var now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func body(points ...string) []byte {
	return []byte(`{"samples":[` + strings.Join(points, ",") + `]}`)
}

func TestDecodeBatch(t *testing.T) {
	ok, err := DecodeBatch(body(point), now, now, 7)
	if err != nil || len(ok) != 1 || ok[0].Accuracy != 3.5 {
		t.Fatal("equator/prime meridian rejected")
	}
	different := strings.Replace(point, "11111111-", "22222222-", 1)
	for name, input := range map[string][]byte{
		"empty":             body(),
		"duplicate":         body(point, point),
		"duplicated field":  body(strings.Replace(point, "3.5", `3.5,"accuracy_m":0`, 1)),
		"escaped duplicate": body(strings.Replace(point, "3.5", `3.5,"lat\u0069tude":0`, 1)),
		"case variant":      body(strings.Replace(point, "latitude", "Latitude", 1)),
		"duplicate samples": []byte(`{"samples":[],"samples":[` + point + `]}`),
		"unknown root":      []byte(`{"samples":[` + point + `],"other":null}`),
		"quoted number":     body(strings.Replace(point, "3.5", `"3.5"`, 1)),
		"missing":           body(strings.Replace(point, `"latitude":0,`, "", 1)),
		"null":              body(strings.Replace(point, "3.5", "null", 1)),
		"longitude":         body(strings.Replace(point, "longitude\":0", "longitude\":181", 1)),
		"latitude":          body(point, strings.Replace(different, "latitude\":0", "latitude\":-91", 1)),
		"time zone":         body(strings.Replace(point, "Z", "+02:00", 1)),
		"accuracy":          body(strings.Replace(point, "3.5", "-1", 1)),
		"event":             body(strings.Replace(point, "11111111-", "other-", 1)),
		"unknown":           body(strings.Replace(point, "3.5", `3.5,"tenant_id":"ignored"`, 1)),
		"overflow":          body(strings.Replace(point, "3.5", "1e500", 1)),
		"trailing":          append(body(point), []byte("{}")...),
		"too large":         append(body(point), bytes.Repeat([]byte(" "), MaxBodyBytes)...),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := DecodeBatch(input, now, now, 7)
			if err != ErrInvalid || got != nil {
				t.Fatal("expected atomic rejection")
			}
		})
	}
}

func TestTimeWindow(t *testing.T) {
	for _, tt := range []struct {
		name            string
		consent, server time.Time
		days            int
		want            error
	}{
		{"disabled", time.Time{}, now, 7, ErrUnavailable},
		{"before grant", now.Add(time.Second), now.Add(time.Hour), 7, ErrInvalid},
		{"clock drift", now.Add(-time.Hour), now.Add(-ClockSkew), 7, nil},
		{"future", now.Add(-time.Hour), now.Add(-ClockSkew - time.Second), 7, ErrInvalid},
		{"unknown plan", now, now, 0, ErrUnavailable},
		{"expired", now, now.AddDate(0, 0, 7), 7, ErrInvalid},
		{"retained", now, now.AddDate(0, 0, 7), 30, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := DecodeBatch(body(point), tt.consent, tt.server, tt.days); err != tt.want {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVaultBindsEveryScopeAndEvent(t *testing.T) {
	const a = "11111111-1111-4111-8111-111111111111"
	const b = "22222222-2222-4222-8222-222222222222"
	if _, err := NewVault(make([]byte, 16)); err == nil {
		t.Fatal("short key accepted")
	}
	v, err := NewVault(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{a, a, a, a}
	s := Sample{a, now, 1.234567, 2.345678, 9.87}
	r, err := v.Seal(scope, s)
	if err != nil {
		t.Fatal(err)
	}
	again, err := v.Seal(scope, s)
	if err != nil || v.aead.NonceSize() != 0 || len(r.Ciphertext) < 28 || len(again.Ciphertext) < 28 ||
		bytes.Equal(again.Ciphertext[:12], r.Ciphertext[:12]) || bytes.Contains(r.Ciphertext, []byte("1.234567")) {
		t.Fatal("encryption failed")
	}
	got, err := v.Open(scope, r)
	if err != nil || got != s {
		t.Fatal("round trip failed")
	}
	for _, changed := range []Scope{{b, a, a, a}, {a, b, a, a}, {a, a, b, a}, {a, a, a, b}} {
		if _, err := v.Open(changed, r); err != ErrUnavailable {
			t.Fatal("cross-scope read")
		}
	}
	other, _ := NewVault(bytes.Repeat([]byte{2}, 32))
	if _, err := other.Open(scope, r); err != ErrUnavailable {
		t.Fatal("accepted wrong key")
	}
	for _, changed := range []Record{{b, now, r.Ciphertext}, {a, now.Add(time.Second), r.Ciphertext}, {a, now, nil}} {
		if _, err := v.Open(scope, changed); err != ErrUnavailable {
			t.Fatal("modified metadata accepted")
		}
	}
	r.Ciphertext[len(r.Ciphertext)-1] ^= 1
	if _, err := v.Open(scope, r); err != ErrUnavailable {
		t.Fatal("tampering accepted")
	}
}
