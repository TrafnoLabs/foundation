package authz

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Builder is the application whose named users build and change
// applications, blueprints, prefabs and entity types (forge 88j-5).
const Builder = "appbuilder"

// Seats tells why a person may not do what only an application's named
// users may (Action.Seat, forge 88j-5, documentation/Apps.md › Built in
// forge 88j-5), as a sentence they read, or "" when they may. It is asked
// at every check of such an action, so it answers from memory.
type Seats func(tenant, user uint64, app string) string

// SeatFree are the resources a person may change without a seat, such as
// the graphs of their own chat modes. It is asked only of somebody without
// one.
type SeatFree func(ctx context.Context, p features.Principal) []string

var (
	seatsOf    atomic.Pointer[Seats]
	seatFreeOf atomic.Pointer[SeatFree]
)

// SetSeats sets where seats are looked up (the application catalog's
// wiring); nil, as in a server or a test without a catalog, asks for none.
func SetSeats(s Seats) {
	if s == nil {
		seatsOf.Store(nil)
		return
	}
	seatsOf.Store(&s)
}

// SetSeatFree sets what needs no seat; nil is nothing.
func SetSeatFree(f SeatFree) {
	if f == nil {
		seatFreeOf.Store(nil)
		return
	}
	seatFreeOf.Store(&f)
}

// SeatCode is the error code of an action refused for want of a seat.
const SeatCode = "needs_seat"

type withoutSeat struct{}

// WithoutSeat is ctx for work a feature does for a person with commands
// that otherwise need a seat, where the feature itself decides what they
// may make: their own chat mode, a page's database.
func WithoutSeat(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutSeat{}, true)
}

// seatFor is why p has no seat of app in tenant, or "". Background work
// and applications need none; an agent has that of the person it acts for,
// or else of whoever made it.
func seatFor(ctx context.Context, p features.Principal, tenant uint64, app string) string {
	s := seatsOf.Load()
	if s == nil || app == "" {
		return ""
	}
	user := p.UserID
	switch p.Kind {
	case features.PrincipalUser:
	case features.PrincipalAgent:
		if user = p.OnBehalfOf; user == 0 {
			if a, ok, err := FindAgent(ctx, p.TenantID, p.AgentID); err == nil && ok {
				user = a.CreatedBy
			}
		}
	default:
		return ""
	}
	if tenant == 0 {
		tenant = p.TenantID
	}
	if why := HeldWhy(tenant, app); why != "" {
		return why
	}
	return (*s)(tenant, user, app)
}

// unseated is why an action that is allowed is refused for want of a seat,
// or "".
func unseated(ctx context.Context, p features.Principal, action, resource string) string {
	pol := installed.Load()
	if seatsOf.Load() == nil || pol == nil {
		return ""
	}
	if v, _ := ctx.Value(withoutSeat{}).(bool); v {
		return ""
	}
	typ, act, _ := actionOf(pol.registry, action)
	path := Split(resource)
	if act.Seat == "" || typ.SeatFree != "" && len(path) > 0 && strings.HasPrefix(path[len(path)-1], typ.SeatFree) {
		return ""
	}
	why := seatFor(ctx, p, tenantOf(resource), act.Seat)
	if why == "" {
		return ""
	}
	for _, free := range freeFor(ctx, p) {
		if f := Split(free); len(f) > 0 && len(f) <= len(path) && slices.Equal(f, path[:len(f)]) {
			return ""
		}
	}
	return why
}

func freeFor(ctx context.Context, p features.Principal) []string {
	f := seatFreeOf.Load()
	if f == nil || p.Kind != features.PrincipalUser {
		return nil
	}
	return (*f)(ctx, p)
}

// SeatApps are the applications some action needs a seat of.
func SeatApps(reg *extensions.Registry) []string {
	var out []string
	for _, t := range ResourceTypes.All(reg) {
		for _, a := range t.Actions {
			if a.Seat != "" && !slices.Contains(out, a.Seat) {
				out = append(out, a.Seat)
			}
		}
	}
	slices.Sort(out)
	return out
}

// lacking are the permissions p has no seat for in its tenant.
func (pol *Policy) lacking(p features.Principal) []string {
	if seatsOf.Load() == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	why := map[string]bool{}
	for _, app := range SeatApps(pol.registry) {
		why[app] = seatFor(ctx, p, p.TenantID, app) != ""
	}
	var out []string
	for _, t := range ResourceTypes.All(pol.registry) {
		for _, a := range t.Actions {
			if why[a.Seat] {
				out = append(out, Permission(t.ID, a.Name))
			}
		}
	}
	return out
}

// freed are p's grants again on what needs no seat, holding only what they
// lack elsewhere.
func (pol *Policy) freed(p features.Principal, lacking []string, held []Held) []Held {
	if len(lacking) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out []Held
	for _, resource := range freeFor(ctx, p) {
		path := Split(resource)
		for _, h := range held {
			on := Split(h.Grant.Resource)
			if len(on) > len(path) || !slices.Equal(on, path[:len(on)]) {
				continue
			}
			var perms []string
			for _, perm := range lacking {
				if h.Role.Holds("*") || slices.Contains(h.Role.Permissions, perm) {
					perms = append(perms, perm)
				}
			}
			if len(perms) > 0 {
				h.Grant.Resource, h.Permissions = strings.Join(path, "/"), perms
				out = append(out, h)
			}
		}
	}
	return out
}

// lessSeats is perms without those lacking, scoped ones too.
func lessSeats(perms, lacking []string) []string {
	if len(lacking) == 0 {
		return perms
	}
	return slices.DeleteFunc(slices.Clone(perms), func(perm string) bool {
		if _, plain, ok := ScopedPermission(perm); ok {
			perm = plain
		}
		return slices.Contains(lacking, perm)
	})
}
