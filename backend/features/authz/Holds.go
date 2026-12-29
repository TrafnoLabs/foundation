package authz

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
)

// Holds tells why an application is held in a tenant, as a sentence its
// people read, or "" when it is not (forge 88j-3, documentation/Apps.md ›
// Built in forge 88j-3). What is in a held app can be read and exported,
// and not changed. It is asked at every check, so it answers from memory.
type Holds func(tenant uint64, app string) string

var holdsOf atomic.Pointer[Holds]

// SetHolds sets where holds are looked up (the application catalog's
// wiring); nil holds nothing.
func SetHolds(h Holds) {
	if h == nil {
		holdsOf.Store(nil)
		return
	}
	holdsOf.Store(&h)
}

// PersonHolds tells why an application is held for one person in a tenant
// where others go on with it (forge 79b-4): a personal tenant in which each
// has a plan of their own. It too answers from memory.
type PersonHolds func(tenant, user uint64, app string) string

var personHoldsOf atomic.Pointer[PersonHolds]

// SetPersonHolds sets where they are looked up; nil holds nothing.
func SetPersonHolds(h PersonHolds) {
	if h == nil {
		personHoldsOf.Store(nil)
		return
	}
	personHoldsOf.Store(&h)
}

// personHeld is why app is held in tenant for p, or for the person an agent
// works for, or "".
func personHeld(p features.Principal, tenant uint64, app string) string {
	h := personHoldsOf.Load()
	user := p.UserID
	if p.Kind == features.PrincipalAgent {
		user = p.OnBehalfOf
	}
	if h == nil || app == "" || tenant == 0 || user == 0 {
		return ""
	}
	return (*h)(tenant, user, app)
}

// HeldWhy is why app is held in tenant, or "" when it is not.
func HeldWhy(tenant uint64, app string) string {
	h := holdsOf.Load()
	if h == nil || app == "" || tenant == 0 {
		return ""
	}
	return (*h)(tenant, app)
}

// HeldFor is HeldWhy for what p does: the server's own work is never held
// back, since it is what keeps a held app's data right.
func HeldFor(ctx context.Context, p features.Principal, app string) string {
	if p.Kind == features.PrincipalService || despite(ctx) {
		return ""
	}
	if why := HeldWhy(p.TenantID, app); why != "" {
		return why
	}
	return personHeld(p, p.TenantID, app)
}

type despiteHolds struct{}

// DespiteHolds is ctx for what somebody outside may do whether or not the
// app is held, since it is theirs to do: taking back a consent, canceling
// their own booking.
func DespiteHolds(ctx context.Context) context.Context {
	return context.WithValue(ctx, despiteHolds{}, true)
}

func despite(ctx context.Context) bool {
	v, _ := ctx.Value(despiteHolds{}).(bool)
	return v
}

// HeldCode is the error code of a change refused because its app is held.
const HeldCode = "app_held"

// managing are the resource types that manage an app rather than use it:
// it can be uninstalled and its access changed while it is held.
var managing = map[string]bool{"app": true, "role": true, "grant": true}

// heldBack is why an action that is allowed is refused all the same: it
// changes something of an app that is held where the resource is. An app's
// own things are under its path (…/app:<id>/…); a type that belongs to an
// app (ResourceType.App) is its own anywhere.
func heldBack(ctx context.Context, p features.Principal, action, resource string) string {
	if holdsOf.Load() == nil && personHoldsOf.Load() == nil || p.Kind == features.PrincipalService || despite(ctx) {
		return ""
	}
	typ, _, _ := strings.Cut(action, ".")
	if managing[typ] {
		return ""
	}
	var apps []string
	for _, seg := range Split(resource) {
		if id, ok := strings.CutPrefix(seg, "app:"); ok {
			apps = append(apps, id)
		}
	}
	if pol := installed.Load(); pol != nil {
		t, act, ok := actionOf(pol.registry, action)
		if !ok || !changes(act.Class) {
			return ""
		}
		if t.App != "" {
			apps = append(apps, t.App)
		}
	} else if strings.HasSuffix(action, ".read") {
		return ""
	}
	for _, app := range apps {
		if why := HeldWhy(tenantOf(resource), app); why != "" {
			return why
		}
		if why := personHeld(p, tenantOf(resource), app); why != "" {
			return why
		}
	}
	return ""
}

type inApp struct{}

// InApp marks ctx as running for an app of the tenant (its page's handler,
// its tool), so that what it does outside the app, such as sending through
// a connector, can be held with it.
func InApp(ctx context.Context, app string) context.Context {
	if app == "" {
		return ctx
	}
	return context.WithValue(ctx, inApp{}, app)
}

// AppIn is the app InApp marked ctx with, or "".
func AppIn(ctx context.Context) string {
	app, _ := ctx.Value(inApp{}).(string)
	return app
}
