package storehtml

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
)

// Pay is the page an order is paid on, Stripe's form inside it (forge
// 74g-1).
type Pay struct {
	Home, Order     string // the shop's address and the order's id
	Total, Currency string
	Key, Secret     string // what opens the form: Stripe's public key, and this session's secret
}

// StripeJS is Stripe's script, which must come from Stripe and be of the
// API version the session was made with.
const StripeJS = "https://js.stripe.com/endive/stripe.js"

// PayScript opens the form. It is the same for every order, so that the
// page's policy can name it by its hash; what differs is in the page.
const PayScript = `(function(){var b=document.getElementById("pay"),w=document.getElementById("wait"),no=function(){w.textContent="Stripe's form did not open here. Use the button below: it takes you to Stripe's own page."};` +
	`if(!window.Stripe){no();return}` +
	`try{window.Stripe(b.getAttribute("data-key")).createEmbeddedCheckoutPage({fetchClientSecret:function(){return Promise.resolve(b.getAttribute("data-secret"))}}).then(function(c){c.mount("#pay");w.remove()}).catch(no)}catch(e){no()}})();`

// PayScriptHash is PayScript's SHA-256, for a Content-Security-Policy.
var PayScriptHash = func() string {
	h := sha256.Sum256([]byte(PayScript))
	return base64.StdEncoding.EncodeToString(h[:])
}()

// PayForm is Stripe's form for any page of ours that takes a payment (forge
// 250b-4: AI credits): what goes where the form is, above a button to
// Stripe's own page, and what goes at the page's end. The page answers with
// PayPolicy.
func PayForm(key, secret string) (form, scripts string) {
	return `<p id="wait" role="status">Opening the payment form…</p><noscript><p>The form needs JavaScript. The button below takes you to Stripe's own page.</p></noscript>` +
			`<div id="pay" style="margin:24px 0;min-height:120px" data-key="` + esc(key) + `" data-secret="` + esc(secret) + `"></div>`,
		`<script src="` + StripeJS + `"></script>` + "\n<script>" + PayScript + "</script>\n"
}

// PayPage draws it. It works again after a reload, and a browser that does
// not open the form has a way on without it.
func PayPage(s Site, p Pay) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section class="cart"><div class="wrap" style="max-width:1080px"><h1>Pay ` + esc(Money(p.Total, p.Currency)) + `</h1>`)
	b.WriteString(`<p class="small">The form is Stripe's, and your card's number goes to Stripe alone: the shop never sees it. What you chose is kept for you for half an hour.</p>`)
	form, scripts := PayForm(p.Key, p.Secret)
	b.WriteString(form)
	b.WriteString(`<form method="post" action="` + esc(p.Home) + `/o/` + esc(p.Order) + `/pay"><p class="actions"><a class="btn ghost" href="` + esc(p.Home) + `/cart?said=back">Back to your cart</a><button class="btn ghost" type="submit">Pay on Stripe's own page</button></p></form>`)
	b.WriteString("</div></section>\n" + scripts)
	return s.private("Pay", "", b.String())
}

// PayPolicy lets the one page that needs it run Stripe's script and show
// Stripe's frames (docs.stripe.com/security/guide, read 2026-12-27), and
// nobody frame it.
var PayPolicy = strings.Join([]string{
	"default-src 'none'",
	"img-src https: http:",
	"style-src 'unsafe-inline'",
	"script-src 'sha256-" + PayScriptHash + "' https://js.stripe.com https://*.js.stripe.com https://checkout.stripe.com",
	"connect-src https://api.stripe.com https://checkout.stripe.com https://link.com https://*.link.com",
	"frame-src https://js.stripe.com https://*.js.stripe.com https://hooks.stripe.com https://checkout.stripe.com https://link.com https://*.link.com",
	// The button's answer sends the browser on to Stripe's own page, which
	// Chrome holds to this too; a business may have that page at an address
	// of its own (docs.stripe.com/payments/checkout/custom-domains)
	"form-action 'self' https:",
	"base-uri 'none'",
	"frame-ancestors 'none'",
}, "; ")
