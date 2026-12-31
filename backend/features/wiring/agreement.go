package wiring

import (
	"context"
	"os"

	core "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Whoever has the license agreement to accept does nothing else until they
// have (forge 88n). The program that has one installs it from an init with
// identity.InstallAgreement. $FOUNDATION_AGREEMENT is off for a server that
// is only tried things on, or a file to ask for in its place.
func init() {
	Register(Feature{
		Name: "agreement",
		Start: func(ctx context.Context, env *Env) error {
			rest.SetHeld(nil)
			if env.Identity == nil || env.Identity.DB == nil {
				return nil
			}
			log := logging.In("identity").Tags("agreement")
			switch from := os.Getenv("FOUNDATION_AGREEMENT"); from {
			case "":
			case "off":
				identity.InstallAgreement(identity.Agreement{})
			default:
				raw, err := os.ReadFile(from)
				if err != nil {
					return log.Wrap(err)
				}
				a, err := identity.ParseAgreement(raw)
				if err != nil {
					return log.Wrap(err)
				}
				identity.InstallAgreement(a)
			}
			gdb := env.Identity.DB
			rest.SetHeld(func(ctx context.Context, p core.Principal) error {
				// As with AccessEnded, what cannot be read holds nobody back
				due, err := identity.AgreementDue(ctx, gdb, p.UserID)
				if err != nil {
					log.Warn(ctx, "whether somebody accepted the agreement cannot be read: %v", err)
					return nil
				}
				if due == nil {
					return nil
				}
				return log.Code(identity.NeedsAgreement).Public("Open Axiom in a browser and accept the license agreement first").New("the license agreement is not accepted")
			})
			return nil
		},
	})
}
