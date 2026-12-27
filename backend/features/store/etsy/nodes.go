package etsy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// The nodes' type ids.
const (
	ListingsID = "store.etsyListings"
	OrdersID   = "store.etsyOrders"
	PictureID  = "store.bringPicture"
)

// Side is the longest side a picture brought is kept at.
const Side = 2400

var log = logging.In("store").Tags("etsy")

// Deps are what Bring picture works with, given when it runs.
type Deps struct {
	Fetcher *web.Fetcher
	Files   recordsfiles.Files
	// Resize draws a picture again: picture.Child in a server
	Resize picture.Resizer
}

// Contribute registers the nodes; deps is read when Bring picture runs.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	file := []cognition.Pin{
		{ID: "columns", Name: "Columns", Type: "json", Description: "Parse CSV's columns, in order"},
		{ID: "rows", Name: "Rows", Type: "json", Description: "Parse CSV's rows, each value as text"},
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ListingsID, Source: "store", Order: 990}, Title: "Read Etsy listings", Category: "Store",
		Description: "Reads the listings file Etsy gives its sellers (Shop Manager, Settings, Options, Download Data) into what products can be made of: title, description as Markdown, price, currency, how many, tags, picture addresses, SKU, options where the file has them, and whether each is to download or to post, guessed from its words. Each has a key it is known by when the file is read again, a problem when it cannot be brought and a note when there is something to look at. Give it the rows of Parse CSV set to text values.",
		Example:     "Read Etsy listings of an uploaded file, then show which are new before making drafts of them",
		Tags:        []string{"store", "etsy", "import", "csv", "listings", "products"},
		Sample:      cognition.Values{"listings": []any{map[string]any{"row": 1, "title": "Barn owl print", "price": "24.00", "currency": "usd", "kind": "physical", "key": "sku:owl-1", "id": "etsy-0b1c2d3e4f5061728394", "problem": ""}}, "missing": []any{}},
		Pins: cognition.Pins{In: file, Out: []cognition.Pin{
			cognition.DataPin("listings", "Listings", "json", "[{row, title, description, price, currency, stock, tags, images (addresses), sku, kind (digital or physical), options, variants: [{option1, option2}], key, id (for its product, made from the key), problem, note}]"),
			cognition.DataPin("missing", "Missing", "json", "What the file has no column for and cannot be read without, such as title; empty when it is a listings file"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			names, rows, err := read(in)
			if err != nil {
				return nil, "", err
			}
			ls, missing := Listings(names, rows)
			return give(map[string]any{"listings": orEmpty(ls), "missing": orEmpty(missing)})
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OrdersID, Source: "store", Order: 991}, Title: "Read Etsy orders", Category: "Store",
		Description: "Adds up the orders file Etsy gives its sellers by month: how many orders, and what buyers paid for things and postage, less discounts and money given back and without the sales tax Etsy collects. Etsy's fees are not in it. It gives amounts alone: buyers' names and addresses in the file go nowhere. Give it the rows of Parse CSV set to text values.",
		Example:     "Read Etsy orders of last year's file, then keep one draft of income for each month",
		Tags:        []string{"store", "etsy", "import", "csv", "orders", "income", "history"},
		Sample:      cognition.Values{"sold": map[string]any{"months": []any{map[string]any{"month": "2026-11", "orders": 31, "amount": "812.40", "last": "2026-11-29"}}, "currency": "usd", "total": "812.40", "orders": 31, "missing": []any{}, "problem": "", "skipped": 0}},
		Pins: cognition.Pins{In: file, Out: []cognition.Pin{
			cognition.DataPin("sold", "Sold", "json", "{months: [{month: YYYY-MM, orders, amount, last: the day of its last order}], currency, total, orders, missing: the columns it cannot be read without, problem, skipped: how many rows were called off or could not be read}"),
		}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			names, rows, err := read(in)
			if err != nil {
				return nil, "", err
			}
			return give(map[string]any{"sold": Orders(names, rows)})
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PictureID, Source: "store", Order: 992}, Title: "Bring picture", Category: "Store", Effects: true, External: true,
		Description: "Fetches one picture (JPEG, PNG, WebP or GIF, at most 15 MB) from a public web address the person gave, such as one of their own listings', and keeps it as an upload of the caller's, drawn again in a child process as a JPEG of at most 2400 pixels, so nothing hidden in the file comes along. An address inside a private network is refused. It never fails the run: Problem says why there is no picture, and Again whether trying later may help.",
		Example:     "Bring picture of each address of an Etsy listing, then save them on its product",
		Tags:        []string{"store", "picture", "image", "download", "import", "url"},
		Sample:      cognition.Values{"file": map[string]any{"id": "f-1", "name": "owl.jpg", "size": 240000, "contentType": "image/jpeg"}, "problem": "", "again": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "url", Name: "Address", Type: "string", Description: "The picture's web address"},
				{ID: "name", Name: "Name", Type: "string", Optional: true, Description: "What to call the file, without its ending; picture when empty"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("file", "File", "json", "The picture a command of the caller's may set: {id, name, size, contentType}; nothing with a problem"),
				cognition.DataPin("problem", "Problem", "string", "Why there is no picture, or empty"),
				cognition.DataPin("again", "Again", "bool", "Whether it may work later")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			out := cognition.Values{"file": nil, "problem": "", "again": false}
			d := deps()
			if d.Fetcher == nil || d.Files == nil || d.Resize == nil {
				return nil, "", errors.New("pictures are not brought on this server")
			}
			url, _ := in["url"].(string)
			name, _ := in["name"].(string)
			p := x.Principal
			res, e := d.Fetcher.Picture(x.Context(), p.TenantID, strings.TrimSpace(url))
			if e != nil {
				out["problem"], out["again"] = e.Message, e.Code == connectors.CodeUnavailable || e.Code == connectors.CodeRateLimited
				return out, cognition.Then, nil
			}
			small, err := d.Resize(x.Context(), res.Body, Side)
			if errors.Is(err, picture.ErrDamaged) || errors.Is(err, picture.ErrTooLarge) {
				out["problem"] = err.Error()
				return out, cognition.Then, nil
			}
			if err != nil {
				return nil, "", log.Wrap(err)
			}
			if name = cut(strings.TrimSpace(name), 80); name == "" {
				name = "picture"
			}
			ref, err := d.Files.Put(x.Context(), p.TenantID, p.UserID, name+".jpg", "image/jpeg", bytes.NewReader(small), picture.MaxBytes)
			if err != nil {
				return nil, "", log.Wrap(err)
			}
			out["file"] = map[string]any{"id": ref.ID, "name": ref.Name, "size": ref.Size, "contentType": ref.ContentType}
			return out, cognition.Then, nil
		},
	})
}

func read(in cognition.Values) ([]string, Rows, error) {
	var cols []struct {
		Name string `json:"name"`
	}
	var rows Rows
	if err := into(in["columns"], &cols); err != nil {
		return nil, nil, fmt.Errorf("columns: %w", err)
	}
	if err := into(in["rows"], &rows); err != nil {
		return nil, nil, fmt.Errorf("rows: %w", err)
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	return names, rows, nil
}

func into(v, out any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// give gives values as plain JSON, as graphs read them.
func give(m map[string]any) (cognition.Values, string, error) {
	out := cognition.Values{}
	err := into(m, &out)
	return out, "", err
}
