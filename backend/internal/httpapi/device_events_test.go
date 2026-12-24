package httpapi

import (
	"testing"

	"github.com/VillaAlexTor/Apu/backend/internal/realtime"
	"github.com/jackc/pgx/v5/pgxpool"
)

func startTestEvents(t *testing.T, s *Server, pool *pgxpool.Pool) {
	t.Helper()
	stop, err := s.StartRealtime(t.Context(), pool, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	if !s.live.bus.Connected() {
		t.Fatal("listener failed to start")
	}
}

func TestIsolatedDeviceEvents(t *testing.T) {
	var c changes
	usage := &watch{topic: realtime.Usage, user: "user", device: "phone", family: "group", changed: make(chan struct{}, 1)}
	location := &watch{topic: realtime.Location, user: "user", device: "phone", family: "group", changed: make(chan struct{}, 1)}
	if !c.subscribe(usage) || !c.subscribe(location) {
		t.Fatal("subscribe failed")
	}
	defer c.remove(usage)
	defer c.remove(location)
	c.publish(realtime.Usage, "other")
	c.publish(realtime.Usage, "phone")
	c.publish(realtime.Usage, "phone")
	if len(location.changed) != 0 || len(usage.changed) != 1 {
		t.Fatal("report event leaked or duplicated")
	}
	<-usage.changed
	c.publish(realtime.Location, "phone")
	if len(location.changed) != 1 || len(usage.changed) != 0 {
		t.Fatal("location event leaked")
	}
	<-location.changed
	c.publish(realtime.Family, "group")
	if len(location.changed) != 1 || len(usage.changed) != 1 {
		t.Fatal("family removal did not reach all topics")
	}
	<-location.changed
	<-usage.changed
	usage.check, location.check = make(chan struct{}, 1), make(chan struct{}, 1)
	usage.tenant, location.tenant = "north", "north"
	usage.session, location.session = "one", "two"
	c.publish(realtime.Session, "one")
	c.publish(realtime.User, "other")
	c.publish(realtime.Tenant, "south")
	if len(usage.check) != 1 || len(location.check) != 0 {
		t.Fatal("access signal escaped its scope")
	}
	<-usage.check
	c.publish(realtime.Tenant, "north")
	c.publish(realtime.User, "user")
	if len(usage.check) != 1 || len(location.check) != 1 || len(usage.changed) != 0 || len(location.changed) != 0 {
		t.Fatal("permission changes must recheck only, without exposing activity")
	}
}
