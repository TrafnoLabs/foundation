package buying

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
)

// Register adds the payment pages, which the workbench opens in a tab of
// their own: it never loads Stripe's script itself.
func Register(router gin.IRouter, deps func() Deps) {
	h := pages{deps}
	router.GET(Path+"/pay/:sale", h.pay)
	router.POST(Path+"/pay/:sale", h.elsewhere)
	router.GET(Path+"/thanks", func(c *gin.Context) {
		show(c, http.StatusOK, "Thank you", "<p>Your AI credits are added as soon as Stripe confirms the payment, mostly within a minute. You can close this tab.</p>")
	})
	router.GET(Path+"/unpaid", func(c *gin.Context) {
		show(c, http.StatusOK, "Nothing was paid", "<p>You can buy AI credits any time in Account › AI. You can close this tab.</p>")
	})
}

type pages struct{ deps func() Deps }

// mine is a sale the caller may pay: one begun in their tenant, by whoever
// may buy there. It answers the caller itself when there is none.
func (h pages) mine(c *gin.Context) (args features.ServiceArgs, d Deps, seller uint64, sale data.Record, ok bool) {
	args, d = rest.Args(c), h.deps()
	id := c.Param("sale")
	missing := func() {
		show(c, http.StatusNotFound, "This page cannot be opened", "<p>Sign in to Axiom as an owner of the tenant the credits are for, then buy them in Account › AI.</p>")
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || d.Seller == nil || args.Principal.Kind != features.PrincipalUser || args.Principal.Guest || May(args) != nil {
		missing()
		return
	}
	seller, err := d.Seller(args.Context())
	if err == nil && seller != 0 {
		sale, _, err = data.Get(service(args.Context(), seller), d.Records, entity, id)
	}
	if err != nil {
		trouble(c, args, err)
		return
	}
	if sale == nil || text(sale, "tenant") != strconv.FormatUint(args.Principal.TenantID, 10) {
		missing()
		return
	}
	return args, d, seller, sale, true
}

// ask asks the sale's Stripe connection, as the seller's Billing.
func (d Deps) ask(args features.ServiceArgs, seller uint64, sale data.Record, op string, with map[string]any) (payments.Session, *connectors.Error) {
	with["id"] = text(sale, "session")
	raw, _ := json.Marshal(with)
	args.Principal = features.AppPrincipal(seller, billing)
	args.Meta = args.Meta.WithFeature("ai-credits")
	var s payments.Session
	out, e := d.Call(args, connectors.Call{Contract: payments.ContractRef, Operation: op, Connection: text(sale, "connection"), Args: raw})
	if e == nil {
		if err := json.Unmarshal(out, &s); err != nil {
			e = connectors.Errorf(connectors.CodeUnavailable, "%s", err.Error())
		}
	}
	return s, e
}

// pay shows Stripe's form. What opens it is read from Stripe each time and
// kept nowhere, so the page may be loaded again until it is paid.
func (h pages) pay(c *gin.Context) {
	args, d, seller, sale, ok := h.mine(c)
	if !ok {
		return
	}
	switch {
	case text(sale, "status") == "paid":
		c.Redirect(http.StatusSeeOther, Path+"/thanks")
		return
	case text(sale, "status") != "open" || text(sale, "session") == "":
		over(c)
		return
	}
	s, e := d.ask(args, seller, sale, "checkout.get", map[string]any{"embed": true})
	switch {
	case e != nil:
		trouble(c, args, e)
	case s.Status == "complete":
		c.Redirect(http.StatusSeeOther, Path+"/thanks")
	case s.Status == "expired":
		over(c)
	case s.ClientSecret == "" && strings.HasPrefix(s.URL, "https://"):
		c.Redirect(http.StatusSeeOther, s.URL)
	case s.ClientSecret == "": // the connection lost its key meanwhile
		trouble(c, args, log.Errorf("a payment form cannot be opened: the connection has no publishable key"))
	default:
		form, scripts := storehtml.PayForm(s.PublishableKey, s.ClientSecret)
		c.Header("Content-Security-Policy", storehtml.PayPolicy)
		// Stripe's form asks which page it is on
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		n := fmt.Sprintf("%d,%03d", number(sale, "credits")/1000, number(sale, "credits")%1000) // whole packs of 1,000
		page(c, http.StatusOK, "Buy "+n+" AI credits", `<p>For `+html.EscapeString(text(sale, "tenantName"))+`: `+n+` credits for $`+html.EscapeString(text(sale, "amount"))+`, paid once. The form is Stripe's: your card's number goes to Stripe alone, and Axiom never sees it.</p>`+
			form+`<form method="post"><button type="submit">Pay on Stripe's own page</button></form>`, scripts)
	}
}

// elsewhere is for a browser that does not open Stripe's form. A session
// cannot change what it is, so it is closed and another begun, on Stripe's
// own page.
func (h pages) elsewhere(c *gin.Context) {
	args, d, seller, sale, ok := h.mine(c)
	if !ok {
		return
	}
	if text(sale, "status") == "open" && text(sale, "session") != "" {
		if s, e := d.ask(args, seller, sale, "checkout.expire", map[string]any{}); e != nil {
			// it was paid meanwhile, or is over already
			if s, e = d.ask(args, seller, sale, "checkout.get", map[string]any{}); e != nil {
				trouble(c, args, e)
				return
			}
			if s.Status == "complete" {
				c.Redirect(http.StatusSeeOther, Path+"/thanks")
				return
			}
			if s.Status != "expired" {
				trouble(c, args, log.Errorf("a payment page could not be closed"))
				return
			}
		}
	} else if text(sale, "status") == "paid" {
		c.Redirect(http.StatusSeeOther, Path+"/thanks")
		return
	}
	url, err := d.Buy(args, int(number(sale, "credits")/Pack), false)
	if err != nil {
		trouble(c, args, err)
		return
	}
	c.Redirect(http.StatusSeeOther, url)
}

func over(c *gin.Context) {
	show(c, http.StatusOK, "This payment page is over", "<p>Nothing was paid. Buy the credits again in Account › AI.</p>")
}

func trouble(c *gin.Context, args features.ServiceArgs, err error) {
	log.Error(args.Context(), err, "a payment page for AI credits cannot be shown")
	show(c, http.StatusBadGateway, "The payment page cannot be shown now", "<p>Nothing was paid. Load this page again in a moment.</p>")
}

// show is a page with nothing in it but words.
func show(c *gin.Context, code int, title, body string) {
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	c.Header("Referrer-Policy", "no-referrer")
	page(c, code, title, body+`<p><a href="/workbench">Open Axiom</a></p>`, "")
}

const style = `:root{color-scheme:light dark}body{margin:0;font:16px/1.5 system-ui,sans-serif;background:light-dark(#f6f7f9,#14161b);color:light-dark(#1b1f27,#e8eaf0)}` +
	`main{max-width:1000px;margin:0 auto;padding:32px 20px}h1{font-size:1.6rem;margin:0 0 8px}a{color:light-dark(#1a56b0,#8ab4ff)}` +
	`button{font:inherit;min-height:44px;padding:8px 18px;border:1px solid currentColor;border-radius:8px;background:none;color:inherit;cursor:pointer}` +
	`#pay{background:#fff;border-radius:12px;overflow:hidden}`

func page(c *gin.Context, code int, title, body, scripts string) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Robots-Tag", "noindex")
	c.Data(code, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(title)+` · Axiom</title><style>`+style+`</style></head><body><main><h1>`+html.EscapeString(title)+`</h1>`+body+`</main>`+scripts+`</body></html>`))
}
