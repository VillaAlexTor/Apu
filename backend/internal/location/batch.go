// Package location handles samples from an authenticated, consenting device.
package location

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"
)

const (
	MaxBodyBytes = 64 << 10
	MaxSamples   = 100
	ClockSkew    = 5 * time.Minute
)

var (
	ErrInvalid     = errors.New("invalid location batch")
	ErrUnavailable = errors.New("location unavailable")
	uuid           = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
)

type Sample struct {
	EventID    string    `json:"event_id"`
	CapturedAt time.Time `json:"captured_at"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Accuracy   float64   `json:"accuracy_m"`
}

func (s Sample) valid() bool {
	_, offset := s.CapturedAt.Zone()
	return uuid.MatchString(s.EventID) && !s.CapturedAt.IsZero() && offset == 0 &&
		s.Latitude >= -90 && s.Latitude <= 90 && s.Longitude >= -180 && s.Longitude <= 180 &&
		s.Accuracy >= 0 && s.Accuracy <= 100000
}

// A signed message must have exactly one meaning. encoding/json's struct
// matching accepts repeated keys and case variants. Read the small fixed
// schema explicitly, rejecting duplicates even when a key uses a JSON escape.
func token(d *json.Decoder, want any) bool {
	got, err := d.Token()
	return err == nil && got == want
}

func readSample(d *json.Decoder) (Sample, bool) {
	if !token(d, json.Delim('{')) {
		return Sample{}, false
	}
	var s Sample
	seen := make(map[string]bool, 5)
	for range 5 {
		field, err := d.Token()
		name, ok := field.(string)
		if err != nil || !ok || seen[name] {
			return Sample{}, false
		}
		seen[name] = true
		value, err := d.Token()
		if err != nil {
			return Sample{}, false
		}
		switch name {
		case "event_id":
			s.EventID, ok = value.(string)
		case "captured_at":
			var at string
			at, ok = value.(string)
			s.CapturedAt, err = time.Parse(time.RFC3339Nano, at)
		case "latitude":
			s.Latitude, ok = value.(float64)
		case "longitude":
			s.Longitude, ok = value.(float64)
		case "accuracy_m":
			s.Accuracy, ok = value.(float64)
		default:
			return Sample{}, false
		}
		if !ok || err != nil {
			return Sample{}, false
		}
	}
	return s, token(d, json.Delim('}'))
}

// Validate the entire signed body before writing any row. The consent start,
// current time and plan history must come from the server.
func DecodeBatch(body []byte, grantedAt, now time.Time, historyDays int) ([]Sample, error) {
	if grantedAt.IsZero() || grantedAt.After(now) || historyDays < 1 || historyDays > 90 {
		return nil, ErrUnavailable
	}
	if len(body) > MaxBodyBytes {
		return nil, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if !token(d, json.Delim('{')) || !token(d, "samples") || !token(d, json.Delim('[')) {
		return nil, ErrInvalid
	}
	cutoff := now.Add(-time.Duration(historyDays) * 24 * time.Hour)
	seen := make(map[string]bool)
	var result []Sample
	for d.More() {
		if len(result) >= MaxSamples {
			return nil, ErrInvalid
		}
		s, ok := readSample(d)
		if !ok || seen[s.EventID] {
			return nil, ErrInvalid
		}
		// Compare at database precision so stored rows never fall outside the window.
		s.CapturedAt = s.CapturedAt.Truncate(time.Microsecond)
		if !s.valid() || s.CapturedAt.Before(grantedAt) || !s.CapturedAt.After(cutoff) || s.CapturedAt.After(now.Add(ClockSkew)) {
			return nil, ErrInvalid
		}
		s.CapturedAt = s.CapturedAt.UTC()
		seen[s.EventID] = true
		result = append(result, s)
	}
	if len(result) == 0 || !token(d, json.Delim(']')) || !token(d, json.Delim('}')) {
		return nil, ErrInvalid
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, ErrInvalid
	}
	return result, nil
}
