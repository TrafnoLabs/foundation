package gtmbook

import (
	"context"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
)

// What a shop needs of a booking page to sell its times (forge 74c-3).

// Page is a booking page as a shop shows it.
type Page struct {
	ID      string
	Minutes int
	Active  bool
}

// Free is a time a page offers, and whose it is.
type Free = calendarbook.Free

// As is the Go to market app in a tenant, who reads and books.
func As(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

// Read gives a booking page, or nil when there is none, or no Go to market
// app in the tenant.
func Read(ctx context.Context, d Deps, tenant uint64, id string) *Page {
	if !calendarbook.ValidID(id) {
		return nil
	}
	r := calendarbook.Get(As(ctx, tenant), d.Records, "gtmBookingPage", id)
	if r == nil {
		return nil
	}
	return &Page{ID: id, Minutes: calendarbook.Num(r, "durationMinutes", 30), Active: calendarbook.Str(r, "status") != "paused"}
}

// Times are a page's free times between two instants, zero for as early or
// as late as the page allows, at most count of them; with rep only theirs.
func Times(ctx context.Context, d Deps, tenant uint64, page, rep string, from, to time.Time, count int) ([]Free, error) {
	l, _, err := free(d, As(ctx, tenant), page, rep, from, to, count)
	return l, err
}

func free(d Deps, as features.ServiceArgs, page, rep string, from, to time.Time, count int) ([]Free, string, error) {
	in := map[string]any{"page": page, "count": count}
	for k, v := range map[string]string{"rep": rep, "from": calendarbook.Instant(from), "to": calendarbook.Instant(to)} {
		if v != "" {
			in[k] = v
		}
	}
	out, err := calendarbook.CallTool(d.Tools, as, "gtm.bookingSlots", in)
	if err != nil {
		return nil, "", err
	}
	return calendarbook.FreeFrom(out)
}
