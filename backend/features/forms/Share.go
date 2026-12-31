package forms

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/ui/qrcode"
)

// ShareQuery is forms.share (forge 45e-2).
const ShareQuery = "forms.share"

// LinkPath is where public forms are served; a form's link is the
// deployment's public address, LinkPath and its token (the public package's
// Path).
const LinkPath = "/f/"

// ShareView is what the Share dialog shows: a form's public link, the
// snippets that embed it and its QR code. Problem says why there is none
// to share yet (an internal form, an unpublished one, no public address).
type ShareView struct {
	Form      string `json:"form"`
	Published bool   `json:"published"`
	Public    bool   `json:"public"`
	Token     string `json:"token,omitempty"`
	// Link is the form's address; Script and Iframe embed it in a page.
	Link   string `json:"link,omitempty"`
	Script string `json:"script,omitempty"`
	Iframe string `json:"iframe,omitempty"`
	// QR is the link's QR code as a data: URL of an SVG; QRSVG the markup.
	QR    string `json:"qr,omitempty"`
	QRSVG string `json:"qrSvg,omitempty"`
	// Base is the public address the link starts with.
	Base    string `json:"base,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Share is a form's ShareView as args may read it, with base the
// deployment's public address ("" when it has none).
func Share(args features.ServiceArgs, deps data.Deps, form, base string) (ShareView, error) {
	r, _, err := data.Get(args, deps, EntityForm, form)
	if err != nil {
		return ShareView{}, err
	}
	if r == nil {
		return ShareView{}, fmt.Errorf("there is no form %s", form)
	}
	v := ShareView{Form: form, Published: !records.IsNull(r["published"])}
	var audience string
	_ = json.Unmarshal(r["audience"], &audience)
	v.Public = audience == "public"
	_ = json.Unmarshal(r["token"], &v.Token)
	switch {
	case !v.Public:
		v.Problem = "This form is for signed-in members, who find it under Requests once it is published. Set its audience to Anyone with the link to share one."
		return v, nil
	case v.Token == "":
		v.Problem = "Publish the form to get its link."
		return v, nil
	}
	path := LinkPath + v.Token
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		v.Link = path
		v.Problem = "This server has no public address yet, so the link works only here. Set it in Settings › Applications › Forms › Public address."
		return v, nil
	}
	v.Base, v.Link = base, base+path
	v.Script = `<script src="` + html.EscapeString(v.Link) + `/embed.js" async></script>`
	v.Iframe = `<iframe src="` + html.EscapeString(v.Link) + `" title="` + html.EscapeString(titleOf(r)) + `" style="width:100%;min-height:640px;border:0" loading="lazy"></iframe>`
	if svg, _, err := qrcode.SVG(v.Link, "M"); err == nil {
		v.QRSVG, v.QR = svg, qrcode.DataURL(svg)
	}
	if !v.Published {
		v.Problem = "The form is not published, so its link answers that it is closed until you publish it again."
	}
	return v, nil
}

func titleOf(r data.Record) string {
	var t string
	_ = json.Unmarshal(r["title"], &t)
	if t == "" {
		t = "Form"
	}
	return t
}

// ContributeShare registers forms.share; base gives a tenant's public
// address (its forms section's, else the deployment's).
func ContributeShare(reg *extensions.Registry, deps func() data.Deps, base func(ctx context.Context, tenant uint64) string) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: ShareQuery, Source: "forms"}, Title: "A form's share link",
		Description: "What a form's Share dialog shows, kept current: {form, published, public (its audience), token, link (the public address and /f/<token>), script (a <script> tag that embeds it, sized to fit), iframe (an <iframe> tag), qr (the link's QR code as a data: URL of an SVG), qrSvg, base, problem (why there is nothing to share yet, such as an internal or never-published form, or no public address)}. Replacing the link (form.rotateToken) changes them all.",
		Params:      json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","description":"The form's id"}},"required":["form"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"form":"7349201"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Form string }
			_ = json.Unmarshal(f.Params(), &p)
			args := f.Args()
			d := deps()
			b := ""
			if base != nil {
				b = base(args.Context(), args.Principal.TenantID)
			}
			return data.RerunKeys(f, d, []string{EntityForm}, func() (map[string]json.RawMessage, error) {
				v, err := Share(args, d, p.Form, b)
				if err != nil {
					return nil, err
				}
				raw, _ := json.Marshal(v)
				keys := map[string]json.RawMessage{}
				_ = json.Unmarshal(raw, &keys)
				// every key is sent, so one that empties is cleared
				for _, k := range []string{"token", "link", "script", "iframe", "qr", "qrSvg", "base", "problem"} {
					if _, ok := keys[k]; !ok {
						keys[k] = json.RawMessage(`""`)
					}
				}
				return keys, nil
			})
		},
	})
}
