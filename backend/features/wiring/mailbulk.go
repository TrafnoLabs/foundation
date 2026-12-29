package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/bulktest"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/dnscheck"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/pace"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/postmark"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/sendgrid"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
)

// Bulk email (forge 62c-1a): mail.bulk@1, the contract for bulk email
// providers, and the Bulk mail test server with its control call; Amazon
// SES (mail.ses, events through SNS) in 62c-1b; the shared send
// allowance (daily cap and pace, the Send allowance node) in 62c-1c; the
// Check sending domain node in 62c-1d; Postmark (mail.postmark) and
// SendGrid (mail.sendgrid), each registering its own webhook, in 62c-2.
func init() {
	Register(Feature{
		Name: "mailbulk",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			mailbulk.Contribute(reg)
			connectors.ContributeBuiltins(reg, "mailbulk", nil, []connectors.Type{postmark.Type(), sendgrid.Type(), ses.Type()})
			bulktest.Contribute(reg)
			pace.Contribute(reg, func() pace.JetStreamFor {
				if env == nil {
					return nil
				}
				return pace.JetStreamFor(env.JetStreamFor)
			}, env.bulkMailLeft)
			dnscheck.Contribute(reg, nil)                                                      // the system's resolver
			bulktest.ContributeLive(reg, func() connections.Deps { return env.Connections() }) // bulktest.call, for forge bulktest
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, bulktest.Type(), postmark.Type(), sendgrid.Type(), ses.Type())
			o.Contracts = append(o.Contracts, mailbulk.Contract(), bulktest.ControlContract())
			o.Impls = append(o.Impls, bulktest.Default.Impl(), postmark.Impl(postmark.Options{}), sendgrid.Impl(sendgrid.Options{}), ses.Impl(ses.Options{}))
		},
	})
}
