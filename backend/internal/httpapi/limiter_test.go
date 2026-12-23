package httpapi

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	limiter := newLoginLimiter(2, time.Minute)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }

	for i := range 2 {
		if !limiter.allow("client") {
			t.Fatalf("attempt %d rejected", i+1)
		}
	}
	if limiter.allow("client") {
		t.Fatal("expected limit to reject the third attempt")
	}

	limiter.allow("abandoned")
	now = now.Add(time.Minute)
	if !limiter.allow("client") {
		t.Fatal("expired window did not reopen")
	}
	if _, ok := limiter.attempts["abandoned"]; ok {
		t.Fatal("expired client retained")
	}
	limiter.reset("client")
	if !limiter.allow("client") {
		t.Fatal("expected reset to allow another attempt")
	}
}
