package subscription

import (
	"errors"
	"testing"
	"time"
)

func TestEffectiveAccess(t *testing.T) {
	end := time.Date(2028, 1, 31, 12, 30, 0, 0, time.UTC)
	grace := end.Add(72 * time.Hour)
	for _, tc := range []struct {
		state        string
		paused       bool
		now          time.Time
		want, access string
	}{
		{"trial", false, end.Add(-time.Second), "trial", "full"},
		{"trial", false, end, "suspended", "blocked"},
		{"active", false, end, "suspended", "blocked"},
		{"active", true, end.Add(-time.Hour), "suspended", "blocked"},
		{"past_due", false, end.Add(-time.Hour), "past_due", "full"},
		{"past_due", false, end, "past_due", "read_only"},
		{"past_due", false, grace, "suspended", "blocked"},
		{"cancelled", false, end.Add(-time.Second), "cancelled", "full"},
		{"cancelled", false, end, "terminated", "blocked"},
		{"terminated", false, end.Add(-time.Hour), "terminated", "blocked"},
	} {
		s := Snapshot{Status: tc.state, Paused: tc.paused, PeriodEnd: end, GraceUntil: &grace}
		got := s.effective(tc.now)
		if got.Status != tc.want || got.Access != tc.access {
			t.Errorf("%+v: %s/%s", tc, got.Status, got.Access)
		}
	}
}

func TestLifecycle(t *testing.T) {
	now := time.Date(2028, 1, 31, 12, 30, 0, 0, time.UTC)
	s := Snapshot{Version: 1, Status: "trial", PeriodStart: now, PeriodEnd: now.Add(14 * 24 * time.Hour), Plan: catalog[1]}
	change := func(action, plan string, want error) {
		t.Helper()
		if got := s.change(Change{Action: action, PlanCode: plan, Version: 1}, now); !errors.Is(got, want) {
			t.Fatalf("%s: %v, want %v", action, got, want)
		}
	}
	change("change_plan", "invalid", ErrInvalid)
	change("pause", "basic", ErrInvalid)
	s.Usage = Usage{Users: 2, Families: 1}
	change("change_plan", "basic", ErrUserLimit)
	s.Usage = Usage{Users: 1, Families: 2}
	change("change_plan", "basic", ErrFamilyLimit)
	change("change_plan", "professional", nil)
	change("pause", "", nil)
	change("pause", "", ErrState)
	pay := func(outcome string, want error) {
		t.Helper()
		if err := s.payment(Payment{Version: 1, Outcome: outcome}, now, 72*time.Hour); !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", outcome, err, want)
		}
	}
	pay("approved", ErrState)
	change("resume", "", nil)
	pay("approved", nil)
	if s.Status != "active" || s.PeriodEnd.Format(time.DateOnly) != "2028-02-29" {
		t.Fatalf("first period: %+v", s)
	}
	end := s.PeriodEnd
	pay("failed", nil)
	pay("failed", ErrState)
	if s.GraceUntil == nil || s.GraceUntil.Sub(end) != 72*time.Hour {
		t.Fatal("incorrect grace period")
	}
	pay("approved", nil)
	if s.GraceUntil != nil || !s.PeriodEnd.Equal(nextMonth(end)) {
		t.Fatal("renewal must preserve paid days")
	}
	change("cancel", "", nil)
	pay("approved", ErrState)
	change("cancel", "", ErrState)
	change("change_plan", "family", ErrState)
	now = s.PeriodEnd
	change("pause", "", ErrState)
}

func TestPaymentInput(t *testing.T) {
	p := Payment{EventID: "12345678-1234-4000-8000-123456789012", Version: 1, Outcome: "approved", AmountMinor: 100, Currency: "EUR"}
	if !p.valid() {
		t.Fatal("expected a valid payment")
	}
	for _, modify := range []func(*Payment){
		func(p *Payment) { p.Version = 0 },
		func(p *Payment) { p.EventID = "invalid" },
		func(p *Payment) { p.AmountMinor = -10 },
		func(p *Payment) { p.AmountMinor = 1000000000 },
		func(p *Payment) { p.Currency = "usd" },
		func(p *Payment) { p.Outcome = "paid" },
	} {
		input := p
		modify(&input)
		if input.valid() {
			t.Errorf("accepted %+v", input)
		}
	}
}
