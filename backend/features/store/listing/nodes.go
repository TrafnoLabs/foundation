package listing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/store/fees"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// The nodes' type ids.
const (
	CheckID    = "store.checkListing"
	PicturesID = "store.showPictures"
	FeesID     = "store.compareFees"
)

const (
	// Side is the longest side a picture is shown to a model at.
	Side = 1024
	// MostPictures is how many of a product's pictures it is shown.
	MostPictures = 6
	mostBytes    = 10 << 20
)

var log = logging.In("store").Tags("listing")

// Deps are what the nodes work with, given when one runs.
type Deps struct {
	Records data.Deps
	// Files opens a product's pictures, and Resize draws them again:
	// picture.Child in a server
	Files interface {
		Open(ctx context.Context, tenant uint64, id string) (io.ReadCloser, records.FileRef, bool, error)
	}
	Resize picture.Resizer
	// Said gives what the caller wrote in the conversation their call
	// belongs to, oldest first; ok is false when it belongs to none.
	Said func(args features.ServiceArgs) (said []string, ok bool, err error)
}

// Contribute registers the nodes; deps is read when one runs.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckID, Source: "store", Order: 993}, Title: "Check listing", Category: "Store", Effects: true,
		Description: "Holds words for a product, written by a model, against what its seller said in this conversation and what the product already says: a material, a size, where or how it was made, a promise, a care or safety claim, a price or a weight nobody gave is found, and so is a run of ten words taken from a long text the seller pasted, which may be a competitor's. Problem says what to ask or leave out, empty when there is nothing. A question of the seller's (is it dishwasher safe?) tells nothing. Run outside a chat, such as by an app on a schedule, there is nobody's word to hold it against: Checked is false, Problem is empty and Found says what a person should look at.",
		Example:     "Check listing of a drafted title and description with the product as it is, and refuse while Problem is not empty",
		Tags:        []string{"store", "listing", "product", "claims", "check", "invented", "copy"},
		Sample:      cognition.Values{"problem": "they never said “dishwasher safe”: ask them, or leave it out", "found": []any{map[string]any{"kind": "care", "what": "dishwasher safe"}}, "checked": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "listing", Name: "Listing", Type: "json", Description: "What was written: any of {title, description, note, tags, options, alts: {picture: words}, price, weight (grams), stock, variants: [{option1, option2, price, was, weight, stock}]}; anything else in it is not looked at"},
				{ID: "product", Name: "Product", Type: "json", Optional: true, Description: "The product as it is, in the same shape, whose words were looked at before; nothing for a new one"},
				{ID: "own", Name: "Own words", Type: "bool", Optional: true, Description: "Whether the seller said that the long text they pasted is their own"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("problem", "Problem", "string", "What to ask the seller or leave out, or empty"),
				cognition.DataPin("found", "Found", "json", "[{kind: care, safety, origin, material, promise, size, number, weight or copied, what: the words, pasted?}]"),
				cognition.DataPin("checked", "Checked", "bool", "Whether there was a conversation to hold it against")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			l, err := listingOf(in["listing"])
			if err != nil {
				return nil, "", err
			}
			was, err := listingOf(in["product"])
			if err != nil {
				return nil, "", err
			}
			told := Told{Known: append(append([]string{}, was.Texts...), was.Numbers...)}
			for _, g := range was.Grams {
				told.Known = append(told.Known, strconv.FormatFloat(g, 'f', -1, 64)+" g")
			}
			told.Own, _ = in["own"].(bool)
			checked := false
			if d := deps(); d.Said != nil {
				if told.Said, checked, err = d.Said(x.ServiceArgs); err != nil {
					return nil, "", log.Wrap(err)
				}
			}
			found, out := Check(l, told), cognition.Values{"problem": "", "checked": checked}
			if checked {
				out["problem"] = Problem(found)
			}
			var plain any
			if err := as(found, &plain); err != nil {
				return nil, "", err
			}
			if plain == nil {
				plain = []any{}
			}
			out["found"] = plain
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PicturesID, Source: "store", Order: 994}, Title: "Show product pictures", Category: "Store", External: true, Effects: true,
		Description: "Gives a product's first six pictures, for a model to look at, to whoever may read the product: small and drawn again in a child process, so nothing else in the files comes along. Which says which picture each one is, by its file's id, with the words it has now. Join Pictures to Ask model.",
		Example:     "Show product pictures of the product talked about, then Ask model what each plainly shows",
		Tags:        []string{"store", "product", "picture", "photo", "alt text", "look"},
		Sample:      cognition.Values{"pictures": chatservice.Pictures{}, "which": []any{map[string]any{"id": "f-1", "alt": "A barn owl on a branch"}}, "left": 0, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), {ID: "product", Name: "Product", Type: "string", Description: "The product's id"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("pictures", "Pictures", toolsnodes.TypePictures, "What to show a model, in the order of Which"),
				cognition.DataPin("which", "Which", "json", "[{id, alt}] of the pictures given"),
				cognition.DataPin("left", "Left out", "number", "How many more the product has"),
				cognition.DataPin("problem", "Problem", "string", "Why there is none, or empty")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := in["product"].(string)
			return pictures(x, deps(), id)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FeesID, Source: "store", Order: 995}, Title: "Compare fees", Category: "Store",
		Description: "Works out what is left of one sale on Etsy and in the seller's own shop, fee by fee, each with how it was worked out and where the fee was read, for a seller in the United States. Etsy's offsite ads are beside it, since they take their fee only from some sales. The fees carry the day they were read; Stale says when that is too long ago. The notes belong with the figures: a marketplace brings its own buyers, and a new shop does not.",
		Example:     "Compare fees for a print of 24.00 with 5.00 of postage: 25.79 is left on Etsy, 27.86 in the own shop",
		Tags:        []string{"store", "etsy", "fees", "compare", "marketplace", "stripe", "price"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "price", Name: "Price", Type: "string", Description: "What the thing costs, such as 24.00"},
				{ID: "postage", Name: "Postage", Type: "string", Optional: true, Description: "What the buyer pays for posting; nothing when it is free or a download"},
				{ID: "tax", Name: "Sales tax", Type: "string", Optional: true, Description: "The sales tax the buyer pays, of which cards take their share too"},
				{ID: "large", Name: "Sold for $10,000", Type: "bool", Optional: true, Description: "Whether the seller sold for $10,000 or more on Etsy in a year"},
				{ID: "on", Name: "On", Type: "string", Optional: true, Description: "The day it is asked, YYYY-MM-DD; today when left out"}},
			Out: []cognition.Pin{
				cognition.DataPin("comparison", "Comparison", "json", "{paid, etsy: {fees: [{name, how, amount, source, url}], total, left}, etsyAd: the same when an offsite ad brought the buyer, own: the same in the seller's shop, more: how much more is left in the own shop, checked, reviewBy, stale, notes}; nothing with a problem"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be worked out, or empty")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			text := func(k string) string { return strings.TrimSpace(asText(in[k])) }
			today := time.Now()
			if on := text("on"); on != "" {
				var err error
				if today, err = time.Parse(time.DateOnly, on); err != nil {
					return cognition.Values{"comparison": nil, "problem": "a day is written 2026-12-27"}, "", nil
				}
			}
			large, _ := in["large"].(bool)
			c, err := fees.Compare(fees.Sale{Price: text("price"), Postage: text("postage"), Tax: text("tax"), Large: large}, today)
			if err != nil {
				return cognition.Values{"comparison": nil, "problem": err.Error()}, "", nil
			}
			var out any
			err = as(c, &out)
			return cognition.Values{"comparison": out, "problem": ""}, "", err
		},
	})
}

func pictures(x *cognition.Exec, d Deps, id string) (cognition.Values, string, error) {
	out := cognition.Values{"pictures": chatservice.Pictures{}, "which": []any{}, "left": 0, "problem": ""}
	if d.Files == nil || d.Resize == nil {
		return nil, "", errors.New("pictures are not looked at on this server")
	}
	if id = strings.TrimSpace(id); id == "" {
		id = "none"
	}
	r, _, err := data.Get(x.ServiceArgs, d.Records, "storeProduct", id)
	if err != nil {
		return nil, "", log.Wrap(err)
	}
	if r == nil {
		out["problem"] = "there is no such product"
		return out, cognition.Then, nil
	}
	var p struct {
		Images []records.FileRef `json:"images"`
		Alts   map[string]string `json:"alts"`
	}
	if err := as(r, &p); err != nil {
		return nil, "", log.Wrap(err)
	}
	var shown chatservice.Pictures
	which := []any{}
	for _, img := range p.Images[:min(MostPictures, len(p.Images))] {
		small, err := small(x.Context(), d, x.Principal.TenantID, img.ID)
		if err != nil {
			return nil, "", log.Wrap(err)
		}
		if small == nil {
			continue
		}
		shown = append(shown, chatservice.Image{MIME: "image/jpeg", Data: small})
		which = append(which, map[string]any{"id": img.ID, "alt": p.Alts[img.ID]})
	}
	out["left"] = max(0, len(p.Images)-MostPictures)
	if len(shown) == 0 {
		out["problem"] = "it has no pictures yet"
		if len(p.Images) > 0 {
			out["problem"] = "its pictures cannot be read"
		}
		return out, cognition.Then, nil
	}
	out["pictures"], out["which"] = shown, which
	return out, cognition.Then, nil
}

// small is a picture drawn again, or nothing when it is gone or damaged.
func small(ctx context.Context, d Deps, tenant uint64, id string) ([]byte, error) {
	r, _, ok, err := d.Files.Open(ctx, tenant, id)
	if err != nil || !ok {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	raw, err := io.ReadAll(io.LimitReader(r, mostBytes+1))
	if err != nil {
		return nil, err
	}
	out, err := d.Resize(ctx, raw, Side)
	if errors.Is(err, picture.ErrDamaged) || errors.Is(err, picture.ErrTooLarge) {
		return nil, nil
	}
	return out, err
}

// wordy are the parts of a product whose words are looked at.
var wordy = []string{"title", "description", "note", "tags", "options", "alts", "option1", "option2"}

// listingOf reads a product as commands and queries write it.
func listingOf(v any) (Listing, error) {
	var l Listing
	var p map[string]any
	if err := as(v, &p); err != nil {
		return l, fmt.Errorf("a listing is an object: %w", err)
	}
	l.add(p)
	vs, _ := p["variants"].([]any)
	for _, v := range vs {
		if m, ok := v.(map[string]any); ok {
			l.add(m)
		}
	}
	imgs, _ := p["images"].([]any)
	for _, v := range imgs {
		if m, ok := v.(map[string]any); ok {
			l.Texts = append(l.Texts, texts(m["alt"])...)
		}
	}
	return l, nil
}

func (l *Listing) add(p map[string]any) {
	for _, k := range wordy {
		l.Texts = append(l.Texts, texts(p[k])...)
	}
	for _, k := range []string{"price", "was", "stock"} {
		if s := asText(p[k]); s != "" {
			l.Numbers = append(l.Numbers, s)
		}
	}
	if g, err := strconv.ParseFloat(asText(p["weight"]), 64); err == nil && g > 0 {
		l.Grams = append(l.Grams, g)
	}
}

// texts are the words of a text, a list or an object's values.
func texts(v any) []string {
	switch t := v.(type) {
	case string:
		if strings.TrimSpace(t) != "" {
			return []string{t}
		}
	case []any:
		var out []string
		for _, e := range t {
			out = append(out, texts(e)...)
		}
		return out
	case map[string]any:
		var keys []string
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var out []string
		for _, k := range keys {
			out = append(out, texts(t[k])...)
		}
		return out
	}
	return nil
}

func asText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func as(v, out any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
