package wiring

import (
	"context"

	feat "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/calendar"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/calendar/caltest"
	"github.com/SgtFlame/foundation/backend/features/calendar/ical"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
	"github.com/SgtFlame/foundation/backend/features/calendar/providers/caldav"
	"github.com/SgtFlame/foundation/backend/features/calendar/providers/google"
	"github.com/SgtFlame/foundation/backend/features/calendar/providers/ics"
	"github.com/SgtFlame/foundation/backend/features/calendar/providers/microsoft"
	calendarsettings "github.com/SgtFlame/foundation/backend/features/calendar/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
)

// Calendar (forge 28): the calendar section, the time and iCalendar nodes
// (.ics parsed in a limited child process), calendar.events@1, the
// Calendar test server with its control call, and the outside calendar
// types CalDAV and ICS feeds (28l), which read every .ics in the child of
// this program, and Google Calendar (28j), signed in with Google and
// pushing changes to the connection's hook. The public booking pages at
// /book/<token>, people's own and Go to market's, and the Personal booking
// link node (forge 28n).
func init() {
	var registry *extensions.Registry
	Register(Feature{
		Name: "calendar",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			calendarsettings.Contribute(reg)
			calendarnodes.Contribute(reg)
			if env != nil {
				registry = reg // the serving registry, not a catalog's
			}
			calendarbook.Contribute(reg, func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }, func() calendarbook.JetStreamFor {
				if env == nil {
					return nil
				}
				return env.JetStreamFor
			})
			calendarnodes.ContributeIcal(reg, func() calendarnodes.IcalDeps {
				d := calendarnodes.IcalDeps{}
				if exe := env.Executable(); exe != "" {
					d.Read = ical.Child(exe)
				}
				if files := env.RecordFiles(); files != nil {
					d.Open = files.Open
				}
				return d
			})
			calendar.Contribute(reg)
			connectors.ContributeBuiltins(reg, "calendar", nil, []connectors.Type{caldav.Type(), google.Type(), ics.Type(), microsoft.Type()})
			caltest.Contribute(reg)
			caltest.ContributeLive(reg, func() connections.Deps { return env.Connections() }) // caltest.call, for forge caltest
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			base := func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }
			all := func(args feat.ServiceArgs) []tools.Tool {
				if registry == nil {
					return nil
				}
				return tools.Available(registry, args)
			}
			calendarbook.Register(router, func() calendarbook.Host {
				return calendarbook.Host{JetStream: env.JetStreamFor, Base: base, Kinds: []calendarbook.Kind{
					calendarbook.Personal{Records: env.RecordDeps(), JetStream: env.JetStreamFor, Tools: all, On: func(ctx context.Context, tenant uint64) bool { return bookingLinks(ctx, env, tenant) }},
					gtmbook.Kind{Deps: gtmbook.Deps{Records: env.RecordDeps(), JetStream: gtmprefs.JetStreamFor(env.JetStreamFor), Tools: all, Base: base}},
				}}
			})
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, caltest.Type(), caldav.Type(), google.Type(), ics.Type(), microsoft.Type())
			o.Contracts = append(o.Contracts, calendar.EventsContract(), caltest.ControlContract())
			o.Impls = append(o.Impls, caltest.Default.Impl(), caldav.Impl(caldav.Options{}), google.Impl(google.Options{}), ics.Impl(ics.Options{}), microsoft.Impl(microsoft.Options{}))
		},
	})
}

// bookingLinks is whether the tenant's administrators let people have
// booking links (forge 28n-2); they do unless they turned it off.
func bookingLinks(ctx context.Context, env *Env, tenant uint64) bool {
	if env.Config == nil {
		return true
	}
	st, err := config.Read[calendarsettings.Settings](env.Config, feat.ServiceArgs{Ctx: ctx, Principal: feat.ServicePrincipal(tenant)}, calendarsettings.SectionID)
	return err == nil && st.BookingLinks
}
