package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	foundation "github.com/SgtFlame/foundation/backend/features"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	gtmtrack "github.com/SgtFlame/foundation/backend/features/gtm/track"
	"github.com/SgtFlame/foundation/backend/features/store/etsy"
	"github.com/SgtFlame/foundation/backend/features/store/listing"
	shophelper "github.com/SgtFlame/foundation/backend/features/store/mode"
	storepublic "github.com/SgtFlame/foundation/backend/features/store/public"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
)

// The Store (forge 74a-2): shops at /s/<tenant>/<shop>, and the Render shop
// page and Shop address nodes. The store library app itself is seeded by
// Forge's starter after billing.
func init() {
	var registry *extensions.Registry
	Register(Feature{
		Name: "store",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			if env != nil {
				registry = reg // the serving registry, not a catalog's
			}
			storepublic.Contribute(reg, func() storepublic.Deps { return storeDeps(env, reg) })
			shophelper.Contribute(reg) // the 🛍️ Shop helper chat mode (forge 74e-2)
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			storepublic.Register(router, func() storepublic.Deps { return storeDeps(env, registry) })
		},
	})
}

func storeDeps(env *Env, reg *extensions.Registry) storepublic.Deps {
	d := storepublic.Deps{Base: func(ctx context.Context, tenant uint64) string { return formsBase(ctx, env, tenant) }}
	if env == nil {
		return d
	}
	d.Records, d.JetStream, d.Files = env.RecordDeps(), env.JetStreamFor, landingFiles(env)
	if exe := env.Executable(); exe != "" {
		d.Resize = picture.Child(exe)
	}
	// the pictures of listings brought from Etsy (forge 74e-1)
	d.Bring = etsy.Deps{Fetcher: webDepsOf().Fetcher, Files: env.RecordFiles(), Resize: d.Resize}
	// what a model writes for the shop (forge 74e-2)
	d.Listing = listing.Deps{Records: d.Records, Files: env.RecordFiles(), Resize: d.Resize, Said: func(args foundation.ServiceArgs) ([]string, bool, error) { return saidInChat(env, args) }}
	d.Script = func(ctx context.Context, tenant uint64) string {
		return gtmtrack.ScriptURL(ctx, trackDeps(env), tenant)
	}
	d.Joins = func(ctx context.Context, tenant uint64, ids []string) map[string]string {
		return landingJoins(ctx, env, tenant, ids)
	}
	d.Assets = func(ctx context.Context, tenant uint64, ids []string) map[string]gtmlanding.Asset {
		return gtmlanding.ReadAssets(ctx, env.RecordDeps(), tenant, ids)
	}
	// a service is booked on the business's booking pages (forge 74c-3), or
	// on a person's booking link (forge 28n-5)
	all := func(args foundation.ServiceArgs) []tools.Tool {
		if reg == nil {
			return nil
		}
		return tools.Available(reg, args)
	}
	d.Book = func() gtmbook.Deps {
		return gtmbook.Deps{Records: env.RecordDeps(), JetStream: env.JetStreamFor, Tools: all}
	}
	d.Links = func() calendarbook.Personal {
		return calendarbook.Personal{Records: env.RecordDeps(), JetStream: env.JetStreamFor, Tools: all, On: func(ctx context.Context, tenant uint64) bool { return bookingLinks(ctx, env, tenant) }}
	}
	// a buyer pays through Billing's Stripe connection (forge 74b-1)
	d.Call = func(args foundation.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
		dp := env.Connectors().Dispatcher
		if dp == nil {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
		}
		return dp.Call(args, c)
	}
	return d
}

// storeGoods gives landing pages' products and collection sections what the
// tenant's shop sells.
func storeGoods(env *Env) gtmlanding.GoodsFunc {
	return func(ctx context.Context, tenant uint64) func(landinghtml.Section) (landinghtml.Shelf, bool) {
		if env == nil {
			return nil
		}
		return storepublic.Goods(ctx, env.RecordDeps(), tenant, formsBase(ctx, env, tenant))
	}
}

// saidInChat gives what the caller wrote in the conversation their call
// belongs to, oldest first; ok is false outside a chat.
func saidInChat(env *Env, args foundation.ServiceArgs) (said []string, ok bool, err error) {
	if args.Meta.ConversationID == 0 || env.Conversations == nil {
		return nil, false, nil
	}
	resp := env.Conversations().Rounds(conversationservice.RoundsArgs{ServiceArgs: args, ConversationID: args.Meta.ConversationID})
	if resp.Common.Code != http.StatusOK {
		return nil, false, errors.New(resp.Common.Message)
	}
	for _, r := range resp.Rounds {
		said = append(said, r.Text)
	}
	return said, true, nil
}
