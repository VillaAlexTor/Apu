package subscription

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

var (
	ErrDeviceLimit   = errors.New("device limit reached")
	ErrGeofenceLimit = errors.New("geofence limit reached")
	ErrInactive      = errors.New("subscription does not allow this operation")
	ErrFamilyLimit   = errors.New("family limit reached")
	ErrUserLimit     = errors.New("user limit reached")
	ErrNotFound      = errors.New("subscription not found")
	ErrForbidden     = errors.New("subscription access forbidden")
	ErrInvalid       = errors.New("invalid subscription request")
	ErrStale         = errors.New("subscription version changed")
	ErrState         = errors.New("invalid subscription transition")
	ErrEventConflict = errors.New("conflicting payment event")
)

type Plan struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Users       int    `json:"users"`
	Families    int    `json:"families"`
	Devices     int    `json:"devices"`
	HistoryDays int    `json:"historyDays"`
	Geofences   int    `json:"geofences"`
	Support     string `json:"support"`
}

var catalog = []Plan{
	{Code: "basic", Name: "Básico", Users: 1, Families: 1, Devices: 2, HistoryDays: 7, Geofences: 3, Support: "standard"},
	{Code: "family", Name: "Familiar", Users: 5, Families: 5, Devices: 10, HistoryDays: 30, Geofences: 10, Support: "priority"},
	{Code: "professional", Name: "Profesional", Users: 20, Families: 20, Devices: 50, HistoryDays: 90, Geofences: 50, Support: "priority"},
}

// HistoryLimits returns retention for all plans, including suspended subscriptions.
func HistoryLimits() map[string]int {
	days := make(map[string]int, len(catalog))
	for _, p := range catalog {
		days[p.Code] = p.HistoryDays
	}
	return days
}

func planByCode(code string) (Plan, error) {
	for _, p := range catalog {
		if p.Code == code {
			return p, nil
		}
	}
	return Plan{}, ErrInvalid
}

type Usage struct {
	Geofences int `json:"geofences"`
	Devices   int `json:"devices"`
	Users     int `json:"users"`
	Families  int `json:"families"`
}

type Snapshot struct {
	TenantID          string             `json:"tenantId"`
	Plan              Plan               `json:"plan"`
	Plans             []Plan             `json:"plans"`
	Usage             Usage              `json:"usage"`
	Status            string             `json:"status"`
	Paused            bool               `json:"paused"`
	Access            string             `json:"access"`
	PeriodStart       time.Time          `json:"periodStart"`
	PeriodEnd         time.Time          `json:"periodEnd"`
	GraceUntil        *time.Time         `json:"graceUntil,omitempty"`
	UpdatedAt         time.Time          `json:"updatedAt"`
	Version           int64              `json:"version"`
	SimulationEnabled bool               `json:"simulationEnabled"`
	RecentSimulations []SimulationRecord `json:"recentSimulations,omitempty"`
	CanCancel         bool               `json:"canCancel"`
}

// SimulationRecord contains only the fields an operator needs to reconcile a
// local test with its event. Payment credentials and account data are absent.
type SimulationRecord struct {
	EventID     string    `json:"eventId"`
	Outcome     string    `json:"outcome"`
	AmountMinor int64     `json:"amountMinor"`
	Currency    string    `json:"currency"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Actor struct {
	TenantID, UserID, Role string
}

type Change struct {
	Version  int64  `json:"version"`
	Action   string `json:"action"`
	PlanCode string `json:"planCode"`
}

type Payment struct {
	Version     int64  `json:"version"`
	EventID     string `json:"eventId"`
	Outcome     string `json:"outcome"`
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

var currencyPattern = regexp.MustCompile("^[A-Z]{3}$")
var eventIDPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func (p Payment) valid() bool {
	return p.Version > 0 && eventIDPattern.MatchString(strings.ToLower(p.EventID)) &&
		(p.Outcome == "approved" || p.Outcome == "failed") &&
		p.AmountMinor > 0 && p.AmountMinor <= 999999999 && currencyPattern.MatchString(p.Currency)
}

// Read-time expiry also applies when no scheduler or payment service is available.
// Keep the underlying status intact so a pause can be lifted without granting time.
func (s Snapshot) effective(now time.Time) Snapshot {
	s.Access = "blocked"
	switch {
	case s.Status == "terminated" || (s.Status == "cancelled" && !now.Before(s.PeriodEnd)):
		s.Status = "terminated"
	case s.Paused:
		s.Status = "suspended"
	case now.Before(s.PeriodEnd):
		s.Access = "full"
	case s.Status == "past_due" && s.GraceUntil != nil && now.Before(*s.GraceUntil):
		s.Access = "read_only"
	default:
		s.Status = "suspended"
	}
	return s
}

func (s Snapshot) cancellable(now time.Time) bool {
	return (s.Status == "active" || s.Status == "past_due" || s.Status == "trial") && now.Before(s.PeriodEnd)
}

func (s *Snapshot) change(c Change, now time.Time) error {
	if c.Version <= 0 || (c.Action == "change_plan") != (c.PlanCode != "") {
		return ErrInvalid
	}
	if s.Version != c.Version {
		return ErrStale
	}
	if s.effective(now).Status == "terminated" {
		return ErrState
	}
	switch c.Action {
	case "change_plan":
		plan, err := planByCode(c.PlanCode)
		if err != nil {
			return err
		}
		if s.Plan == plan || s.Status == "cancelled" {
			return ErrState
		}
		if s.Usage.Families > plan.Families {
			return ErrFamilyLimit
		}
		if s.Usage.Users > plan.Users {
			return ErrUserLimit
		}
		if s.Usage.Devices > plan.Devices {
			return ErrDeviceLimit
		}
		if s.Usage.Geofences > plan.Geofences {
			return ErrGeofenceLimit
		}
		s.Plan = plan
	case "pause":
		if s.Paused || s.effective(now).Access == "blocked" {
			return ErrState
		}
		s.Paused = true
	case "resume":
		if !s.Paused {
			return ErrState
		}
		s.Paused = false
	case "cancel":
		if !s.cancellable(now) {
			return ErrState
		}
		s.Status, s.GraceUntil = "cancelled", nil
	default:
		return ErrInvalid
	}
	return nil
}

// Use the last valid day of the next month, including February.
func nextMonth(t time.Time) time.Time {
	first := t.AddDate(0, 0, 1-t.Day())
	lastDay := first.AddDate(0, 2, -1).Day()
	return first.AddDate(0, 1, min(t.Day(), lastDay)-1)
}

func (s *Snapshot) payment(p Payment, now time.Time, grace time.Duration) error {
	if s.Version != p.Version {
		return ErrStale
	}
	if s.Paused || s.Status == "cancelled" || s.Status == "terminated" {
		return ErrState
	}
	switch p.Outcome {
	case "approved":
		start := now
		if s.Status != "trial" && start.Before(s.PeriodEnd) {
			start = s.PeriodEnd
		}
		if !now.Before(s.PeriodEnd) || s.Status == "trial" {
			s.PeriodStart = now
		}
		s.PeriodEnd, s.Status, s.GraceUntil = nextMonth(start), "active", nil
	case "failed":
		// A retry never extends grace. Respect the remaining paid or trial period.
		if s.Status == "past_due" {
			return ErrState
		}
		until := s.PeriodEnd.Add(grace)
		s.Status, s.GraceUntil = "past_due", &until
	default:
		return ErrInvalid
	}
	return nil
}
