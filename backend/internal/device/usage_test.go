package device

import (
	"bytes"
	"strings"
	"testing"
)

func TestReportSchema(t *testing.T) {
	const app = `{"name":"Lectura","minutes":10}`
	const valid = `{"day":"2026-03-02","minutes":80,"partial":false,"apps":[` + app + `]}`
	for _, body := range []string{valid, `{"day":"2024-02-29","apps":[],"minutes":0,"partial":true}`} {
		if _, e := decodeReport([]byte(body)); e != nil {
			t.Fatalf("valid report refused: %v", e)
		}
	}
	for _, p := range [][2]string{
		{"03-02", "02-30"}, {"80", "1441"}, {"80", "-1"}, {"80", "null"}, {"80", "9"}, {"false", "null"}, {"false", "false,\"partial\":true"},
		{"false", "false,\"unknown\":5"}, {"partial", "Partial"}, {"day", "date"}, {"[", "null,\"apps\":["},
		{"Lectura", " "}, {"Lectura", " Lectura"}, {"Lectura", "Lee\\u202E"}, {"Lectura", strings.Repeat("a", 61)},
		{"10", "0"}, {"10", "3.2"}, {app, "null"}, {app, app + "," + strings.Replace(app, "Lectura", "lectura", 1)},
		{app, app + `,{"name":"Arte","minutes":12}`}, {app, app + `,{"name":"2","minutes":8},{"name":"3","minutes":8},{"name":"4","minutes":7},{"name":"5","minutes":6},{"name":"6","minutes":6}`},
		{"10", "10,\"package\":\"id\""}, {"10", "10,\"minutes\":1"}, {"false,\"apps\":[", "false,\"apps\":[null,"}, {"2026-03-02", "2026-3-2"},
	} {
		if _, err := decodeReport([]byte(strings.Replace(valid, p[0], p[1], 1))); err != ErrUsage {
			t.Errorf("accepted replacement %q", p)
		}
	}
	for _, raw := range []string{valid + valid, valid + "!", valid[:len(valid)-1], valid + strings.Repeat(" ", MaxUsageBody), strings.Replace(valid, "Lectura", "\xff", 1)} {
		if _, err := decodeReport([]byte(raw)); err != ErrUsage {
			t.Error("accepted bad encoding, trailing data or size")
		}
	}
}

func TestSnapshotSchema(t *testing.T) {
	const valid = `{"day":"2026-03-02","minutes":0,"partial":false,"apps":[],"snapshot":{"observedAt":"2026-03-02T06:10:00Z","batteryPercent":54,"charging":true,"internet":"unverified"}}`
	report, err := decodeReport([]byte(valid))
	if err != nil || report.Snapshot == nil || report.Snapshot.BatteryPercent != 54 {
		t.Fatal("valid snapshot rejected")
	}
	for _, invalid := range [][2]string{
		{"54", "101"}, {"54", "-1"}, {"54", "null"}, {"true", "null"}, {"true", "true,\"ssid\":\"hidden\""},
		{"00Z", "12Z"}, {"00Z", "00.123Z"}, {"unverified", "5G"}, {"\"partial\":false,", ""},
		{"\"charging\":true,", ""}, {"54", "54,\"batteryPercent\":10"},
	} {
		if _, err := decodeReport([]byte(strings.Replace(valid, invalid[0], invalid[1], 1))); err != ErrUsage {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func TestReportKey(t *testing.T) {
	store := NewStore(nil)
	for _, secret := range [][]byte{nil, make([]byte, 32), bytes.Repeat([]byte{1}, 31)} {
		if _, err := store.Reports(secret); err == nil {
			t.Error("accepted invalid master")
		}
	}
}
