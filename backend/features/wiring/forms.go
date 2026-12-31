package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/forms"
	formspublic "github.com/SgtFlame/foundation/backend/features/forms/public"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/gin-gonic/gin"
)

// Forms (forge 45a): the form resource type and form.publish,
// form.unpublish, form.revert, form.rotateToken and form.submit, the
// forms.definition, forms.submissions, forms.fill (the Form view, 45c) and forms.share (the Share dialog, 45e-2) queries; the public pages at /f/<token> (forge 45b) with the tenant's forms section (branding, Turnstile; 45b-2b); the forms library app's
// definitions are features/forms/app, seeded by Forge's starter.
func init() {
	Register(Feature{
		Name: "forms",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			forms.ContributeAccess(reg)
			formspublic.ContributeSettings(reg)
			forms.Contribute(reg, func() recordsdata.Deps { return env.RecordDeps() })
			forms.ContributeQueries(reg, func() recordsdata.Deps { return env.RecordDeps() })
			forms.ContributeFill(reg, func() recordsdata.Deps { return env.RecordDeps() })
			forms.ContributeShare(reg, func() recordsdata.Deps { return env.RecordDeps() }, func(ctx context.Context, tenant uint64) string {
				return formsBase(ctx, env, tenant)
			})
			return nil
		},
		// The public form pages (forge 45b) at /f/<token>
		Routes: func(router gin.IRouter, env *Env) {
			formspublic.Register(router, func() formspublic.Deps {
				return formspublic.Deps{Records: env.RecordDeps(), JetStream: env.JetStreamFor, Offer: func(ctx context.Context, tenant uint64, entity string) (path, field string) {
					if entity != "supTicket" { // only a form that makes tickets asks for help
						return "", ""
					}
					return helpOffer(ctx, env, tenant), "subject"
				}, Settings: func(ctx context.Context, tenant uint64) formspublic.Settings {
					if env.Config == nil {
						return formspublic.Settings{}
					}
					// as the tenant's service, so a tenant's settings are read and nobody's own
					st, _ := config.Read[formspublic.Settings](env.Config, foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, formspublic.SectionID)
					return st
				}}
			})
		},
	})
}

// formsBase is where a tenant's form links point (forge 45e-2): its forms
// section's public address, else the deployment's (the connector hooks'
// public base URL, else serve's --public-url).
func formsBase(ctx context.Context, env *Env, tenant uint64) string {
	if env == nil {
		return ""
	}
	if env.Config != nil {
		args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}
		if st, err := config.Read[formspublic.Settings](env.Config, args, formspublic.SectionID); err == nil && st.PublicURL != "" {
			return st.PublicURL
		}
		if l, err := config.Read[hooks.Limits](env.Config, args, hooks.SectionID); err == nil && l.PublicBaseURL != "" {
			return l.PublicBaseURL
		}
	}
	return env.Connections().PublicBase
}
