package intellogin

import (
	"fmt"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock               { return &clock{t: time.Unix(1700000000, 0)} }

func TestTakeIsSingleUse(t *testing.T) {
	f := NewFlows(newClock().now)
	f.PutState("s", "v", "http://127.0.0.1:1/api/intel/callback")
	p, ok := f.Take("s")
	if !ok || p.Verifier != "v" || p.RedirectURI == "" {
		t.Fatalf("first take: %+v %v", p, ok)
	}
	if _, ok := f.Take("s"); ok {
		t.Fatal("second take succeeded")
	}
	if _, ok := f.Take("nope"); ok {
		t.Fatal("unknown state taken")
	}
}

func TestStateTTL(t *testing.T) {
	c := newClock()
	f := NewFlows(c.now)
	f.PutState("a", "v", "r")
	c.add(StateTTL - time.Second)
	f.PutState("b", "v", "r")
	c.add(time.Second)
	if _, ok := f.Take("a"); ok {
		t.Fatal("expired state taken")
	}
	if _, ok := f.Take("b"); !ok {
		t.Fatal("fresh state missing")
	}
}

func TestStateCapEvictsOldest(t *testing.T) {
	f := NewFlows(newClock().now)
	for i := 0; i < MaxStates+3; i++ {
		f.PutState(fmt.Sprint("s", i), "v", "r")
	}
	if f.Len() != MaxStates {
		t.Fatalf("len %d", f.Len())
	}
	for i := 0; i < 3; i++ {
		if _, ok := f.Take(fmt.Sprint("s", i)); ok {
			t.Fatalf("s%d should be evicted", i)
		}
	}
	if _, ok := f.Take("s10"); !ok {
		t.Fatal("newest evicted")
	}
}

func TestDeviceReplaceAndExpiry(t *testing.T) {
	c := newClock()
	f := NewFlows(c.now)
	if _, ok := f.Device(); ok {
		t.Fatal("unexpected device")
	}
	f.SetDevice(DeviceAuth{DeviceCode: "d1", ExpiresIn: 600, Interval: 5})
	f.SetDevice(DeviceAuth{DeviceCode: "d2", ExpiresIn: 600})
	d, ok := f.Device()
	if !ok || d.DeviceCode != "d2" || d.Interval != DefaultInterval {
		t.Fatalf("%+v %v", d, ok)
	}
	c.add(600 * time.Second)
	if _, ok := f.Device(); ok {
		t.Fatal("expired device returned")
	}
	f.SetDevice(DeviceAuth{DeviceCode: "d3", ExpiresIn: 600, Interval: 5})
	f.ClearDevice()
	if _, ok := f.Device(); ok {
		t.Fatal("cleared device returned")
	}
}

func TestTryPollSpacingAndSlowDown(t *testing.T) {
	c := newClock()
	f := NewFlows(c.now)
	if _, ok := f.TryPoll(); ok {
		t.Fatal("poll without device")
	}
	f.SetDevice(DeviceAuth{DeviceCode: "d", ExpiresIn: 600, Interval: 5})
	if _, ok := f.TryPoll(); !ok {
		t.Fatal("first poll refused")
	}
	c.add(4 * time.Second)
	if _, ok := f.TryPoll(); ok {
		t.Fatal("early poll allowed")
	}
	c.add(time.Second)
	if _, ok := f.TryPoll(); !ok {
		t.Fatal("poll at interval refused")
	}
	f.SlowDown()
	c.add(9 * time.Second)
	if _, ok := f.TryPoll(); ok {
		t.Fatal("poll before raised interval allowed")
	}
	c.add(time.Second)
	d, ok := f.TryPoll()
	if !ok || d.Interval != 10*time.Second {
		t.Fatalf("%+v %v", d, ok)
	}
}
