package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestInterval(t *testing.T) {
	for _, d := range []time.Duration{-time.Minute, time.Second, 25 * time.Hour} {
		if validInterval(d) {
			t.Fatalf("accepted %v", d)
		}
	}
	for _, d := range []time.Duration{0, time.Minute, 24 * time.Hour} {
		if !validInterval(d) {
			t.Fatalf("invalid interval %v", d)
		}
	}
}

func TestMaintenanceSchedule(t *testing.T) {
	for _, tt := range []struct {
		name            string
		interval        time.Duration
		apply, full, ok bool
		calls           int
	}{
		{"one shot", 0, true, true, true, 1},
		{"failed", time.Minute, true, true, false, 1},
		{"preview", time.Minute, false, true, true, 2},
		{"idle", time.Minute, true, false, true, 2},
		{"backlog", time.Minute, true, true, true, 24},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
				defer cancel()
				n := 0
				got := schedule(ctx, tt.interval, tt.apply, func(context.Context) (bool, bool) {
					n++
					if n > tt.calls {
						t.Fatal("excessive retry")
					}
					return tt.full, tt.ok
				})
				if n != tt.calls || got != tt.ok {
					t.Fatalf("calls=%v success=%v", n, got)
				}
			})
		})
	}
}
