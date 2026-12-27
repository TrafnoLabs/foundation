package gtmbook

import (
	"context"
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// What a shop needs of a booking page to sell its times (forge 74c-3).

// Page is a booking page as a shop shows it.
type Page struct {
	ID      string
	Minutes int
	Active  bool
}

// As is the Go to market app in a tenant, who reads and books.
func As(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

// Read gives a booking page, or nil when there is none, or no Go to market
// app in the tenant.
func Read(ctx context.Context, d Deps, tenant uint64, id string) *Page {
	if !validID(id) {
		return nil
	}
	r := get(As(ctx, tenant), d, "gtmBookingPage", id)
	if r == nil {
		return nil
	}
	p := &Page{ID: id, Minutes: 30, Active: str(r, "status") != "paused"}
	var mins float64
	if json.Unmarshal(r["durationMinutes"], &mins) == nil && mins > 0 {
		p.Minutes = int(mins)
	}
	return p
}

// Free is a time a page offers, and whose it is.
type Free struct {
	Start time.Time
	Rep   string
}

// Times are a page's free times between two instants, zero for as early or
// as late as the page allows, at most count of them; with rep only theirs.
func Times(ctx context.Context, d Deps, tenant uint64, page, rep string, from, to time.Time, count int) ([]Free, error) {
	say := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	slots, _, err := free(d, As(ctx, tenant), page, rep, say(from), say(to), count)
	if err != nil {
		return nil, err
	}
	var out []Free
	for _, s := range slots {
		if at, err := time.Parse(time.RFC3339, s.Start); err == nil {
			out = append(out, Free{at.UTC(), s.Rep})
		}
	}
	return out, nil
}

// Zone is a zone by its IANA name, or nil.
func Zone(name string) *time.Location {
	if name == "" || len(name) > 64 || name == "Local" {
		return nil
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return l
}
