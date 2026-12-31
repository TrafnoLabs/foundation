package voice

import (
	"slices"
	"testing"
	"time"
)

func TestZones(t *testing.T) {
	for n, want := range map[string][]string{
		"+15125550123":  {"America/Chicago"},
		"+18085550123":  {"Pacific/Honolulu"},
		"+16025550123":  {"America/Phoenix"},
		"+18005550123":  nil, // toll-free: anywhere
		"+4930901820":   {"Europe/Berlin"},
		"+819012345678": {"Asia/Tokyo"},
	} {
		if got := Zones(n); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", n, got, want)
		}
	}
	if z := Zones("+12085550123"); !slices.Contains(z, "America/Boise") { // Idaho is split
		t.Errorf("Idaho: %v", z)
	}
	for p, list := range zones() {
		for _, z := range list {
			if _, err := time.LoadLocation(z); err != nil {
				t.Errorf("%s: %v", p, err)
			}
		}
	}
}

func TestNumbers(t *testing.T) {
	list, unread, more := Numbers("(512) 555-0123\n512.555.0123, +44 20 7946 0000;nobody\n\n911")
	if !slices.Equal(list, []string{"+15125550123", "+442079460000"}) || unread != 2 || more {
		t.Errorf("%v %d %v", list, unread, more)
	}
}
