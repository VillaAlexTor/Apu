package httpapi

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/identity"
	"github.com/VillaAlexTor/Apu/backend/internal/subscription"
)

func TestConcurrentPaymentEventsPostgres(t *testing.T) {
	pool := familyTestDatabase(t)
	ctx := t.Context()
	op := identity.User{ID: testUserID}
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,display_name,platform_role)
 VALUES($1,'op@example.invalid','Operator','platform_admin')`, op.ID); err != nil {
		t.Fatal(err)
	}
	tenant, err := identity.NewStore(pool).CreateTenant(ctx, op, "Pagos", "pagos")
	if err != nil {
		t.Fatal(err)
	}
	plans := subscription.NewStore(pool, 72*time.Hour, true)
	actor := subscription.Actor{UserID: op.ID, TenantID: tenant.ID, Role: "platform_admin"}
	type outcome struct {
		snapshot subscription.Snapshot
		err      error
	}
	submit := func(p subscription.Payment, distinct bool) []outcome {
		t.Helper()
		results := make([]outcome, 8)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range results {
			wg.Go(func() {
				attempt := p
				if distinct {
					attempt.EventID = fmt.Sprintf("34345678-1234-4000-8000-%012d", i)
				}
				<-start
				results[i].snapshot, results[i].err = plans.Simulate(ctx, actor, attempt)
			})
		}
		close(start)
		wg.Wait()
		return results
	}
	payment := subscription.Payment{EventID: "12345678-1234-4000-8000-123456789012", Version: 1, Outcome: "approved", AmountMinor: 350, Currency: "BOB"}
	duplicates := submit(payment, false)
	first := duplicates[0].snapshot
	for _, r := range duplicates {
		s := r.snapshot
		if r.err != nil || s.Version != 2 || s.Status != "active" || len(s.RecentSimulations) != 1 || !s.PeriodEnd.Equal(first.PeriodEnd) {
			t.Fatalf("identical event repeated a transition or failed: version=%d err=%v", s.Version, r.err)
		}
	}
	payment.Version = 2
	winners := 0
	for _, r := range submit(payment, true) {
		if errors.Is(r.err, subscription.ErrStale) {
			continue
		}
		if r.err != nil || r.snapshot.Version != 3 || !r.snapshot.PeriodEnd.After(first.PeriodEnd) {
			t.Fatalf("competing payments: %v", r.err)
		}
		winners++
	}
	var payments, events int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM simulated_payments WHERE tenant_id=$1),
 (SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND action='subscription.simulation_approved')`, tenant.ID).Scan(&payments, &events)
	if err != nil || winners != 1 || payments != 2 || events != 2 {
		t.Fatalf("competing payments: winners=%d payments=%d audit=%d err=%v", winners, payments, events, err)
	}
}
