package storepublic

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// elsewhereCookie is a buyer's browser in which Stripe's form did not open:
// it is sent to Stripe's own page instead, for the hour it lasts.
const elsewhereCookie = "shop_pay"

func (v *visit) elsewhere() bool {
	c, err := v.c.Cookie(elsewhereCookie)
	return err == nil && c == "stripe"
}

// payPage is the page an order is paid on, Stripe's form inside it (forge
// 74g-1). What opens the form is read from Stripe each time and kept
// nowhere, so the page may be loaded again until it is paid or runs out.
func payPage(v *visit) {
	o := v.order(v.c.Param("order"))
	if o == nil {
		v.missing("Order")
		return
	}
	if o.Payment != "pending" || o.Session == "" {
		v.to(v.home + "/o/" + o.ID)
		return
	}
	raw, _ := json.Marshal(map[string]any{"id": o.Session, "embed": true})
	args := v.args
	args.Meta = args.Meta.WithFeature("store-checkout")
	out, e := v.d.Call(args, connectors.Call{Contract: payments.ContractRef, Operation: "checkout.get", Connection: o.Connection, Args: raw})
	if e != nil {
		trouble(v.c, e)
		return
	}
	var s payments.Session
	if err := json.Unmarshal(out, &s); err != nil {
		trouble(v.c, err)
		return
	}
	switch {
	case s.Status == "expired":
		v.to(v.home + "/cart?said=late")
		return
	case s.Status == "complete":
		v.to(v.home + "/o/" + o.ID)
		return
	case s.ClientSecret == "" && strings.HasPrefix(s.URL, "https://"):
		v.to(s.URL)
		return
	case s.ClientSecret == "": // the connection lost its key meanwhile
		trouble(v.c, errors.New("an order's payment form cannot be opened: the connection has no publishable key"))
		return
	}
	res := storehtml.PayPage(v.dressed(), storehtml.Pay{Home: v.home, Order: o.ID, Total: o.Total, Currency: o.Currency, Key: s.PublishableKey, Secret: s.ClientSecret})
	v.own("strict-origin-when-cross-origin", "'self'")
	v.c.Writer.Header().Set("Content-Security-Policy", payPolicy)
	v.c.String(http.StatusOK, res.HTML)
}

// payPolicy lets the one page that needs it run Stripe's script and show
// Stripe's frames (docs.stripe.com/security/guide, read 2026-12-27), and
// nobody frame it.
var payPolicy = strings.Join([]string{
	"default-src 'none'",
	"img-src https: http:",
	"style-src 'unsafe-inline'",
	"script-src 'sha256-" + storehtml.PayScriptHash + "' https://js.stripe.com https://*.js.stripe.com https://checkout.stripe.com",
	"connect-src https://api.stripe.com https://checkout.stripe.com https://link.com https://*.link.com",
	"frame-src https://js.stripe.com https://*.js.stripe.com https://hooks.stripe.com https://checkout.stripe.com https://link.com https://*.link.com",
	"form-action 'self'",
	"base-uri 'none'",
	"frame-ancestors 'none'",
}, "; ")

// payElsewhere is for a buyer whose browser does not open Stripe's form. A
// session cannot change what it is, and a new one for the same order would
// be too short for Stripe, so the order is let go and its cart, which is
// still there, is paid on Stripe's own page.
func payElsewhere(v *visit, _ url.Values) {
	o := v.order(v.c.Param("order"))
	if o == nil {
		v.missing("Order")
		return
	}
	mine, _ := v.c.Cookie(orderCookie)
	if o.Payment != "pending" || mine != o.ID || v.close(o) { // only its buyer's browser has the cart
		v.to(v.home + "/o/" + o.ID)
		return
	}
	v.keep(elsewhereCookie, "stripe", time.Hour)
	v.to(v.home + "/cart?said=stripe")
}
