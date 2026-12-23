package httpapi

import "testing"

func TestIsolatedDeviceEvents(t *testing.T) {
	var c changes
	usage := &watch{topic: usageTopic, user: "user", device: "phone", family: "group", changed: make(chan struct{}, 1)}
	location := &watch{topic: locationTopic, user: "user", device: "phone", family: "group", changed: make(chan struct{}, 1)}
	if !c.subscribe(usage) || !c.subscribe(location) {
		t.Fatal("subscribe failed")
	}
	defer c.remove(usage)
	defer c.remove(location)
	c.invalidate(usageTopic, "other", "")
	c.invalidate(usageTopic, "phone", "")
	c.invalidate(usageTopic, "phone", "")
	if len(location.changed) != 0 || len(usage.changed) != 1 {
		t.Fatal("report event leaked or duplicated")
	}
	<-usage.changed
	c.invalidate(locationTopic, "phone", "")
	if len(location.changed) != 1 || len(usage.changed) != 0 {
		t.Fatal("location event leaked")
	}
	<-location.changed
	c.notify("", "group")
	if len(location.changed) != 1 || len(usage.changed) != 1 {
		t.Fatal("family removal did not reach all topics")
	}
}
