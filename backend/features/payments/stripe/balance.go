package stripe

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

// sSource is what a balance transaction is about, expanded: a charge and a
// refund name their payment.
type sSource struct {
	ID            string
	PaymentIntent ref
}

func (s *sSource) UnmarshalJSON(b []byte) error {
	var r ref
	if err := r.UnmarshalJSON(b); err != nil {
		return err
	}
	s.ID = string(r)
	if len(b) > 0 && b[0] == '{' {
		var o struct {
			PaymentIntent ref `json:"payment_intent"`
		}
		if err := json.Unmarshal(b, &o); err != nil {
			return err
		}
		s.PaymentIntent = o.PaymentIntent
	}
	return nil
}

type sBalanceTransaction struct {
	ID                string  `json:"id"`
	Type              string  `json:"type"`
	ReportingCategory string  `json:"reporting_category"`
	Amount            int64   `json:"amount"`
	Fee               int64   `json:"fee"`
	Net               int64   `json:"net"`
	Currency          string  `json:"currency"`
	Created           int64   `json:"created"`
	AvailableOn       int64   `json:"available_on"`
	Description       string  `json:"description"`
	Source            sSource `json:"source"`
}

func (b sBalanceTransaction) ours() payments.BalanceTransaction {
	category := b.ReportingCategory
	if category == "" {
		category = b.Type
	}
	return payments.BalanceTransaction{ID: b.ID, Category: Camel(category), Type: Camel(b.Type), Amount: b.Amount, Fee: b.Fee, Net: b.Net, Currency: b.Currency,
		CreatedAt: When(b.Created), AvailableAt: When(b.AvailableOn), Description: b.Description, Source: b.Source.ID, PaymentIntent: string(b.Source.PaymentIntent)}
}

// mostPages is how far back a first balance.list looks: Stripe lists only
// newest first, so the oldest are found by paging back to from.
const mostPages = 100

// balanceList gives the balance's changes oldest first, after a
// transaction or from a time.
func (x *Session) balanceList(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[struct {
		After string `json:"after"`
		From  string `json:"from"`
		Limit int    `json:"limit"`
	}](args)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	type page struct {
		Data    []sBalanceTransaction `json:"data"`
		HasMore bool                  `json:"has_more"`
	}
	q := url.Values{"expand[]": {"data.source"}}
	var found []sBalanceTransaction // oldest first
	more := false
	if in.After != "" {
		if _, err := idPath(in.After); err != nil {
			return nil, err
		}
		q.Set("limit", strconv.Itoa(limit))
		q.Set("ending_before", in.After)
		var p page
		if err := x.call(ctx, http.MethodGet, "/v1/balance_transactions", q, "", &p); err != nil {
			return nil, err
		}
		slices.Reverse(p.Data)
		found, more = p.Data, p.HasMore
	} else {
		q.Set("limit", "100")
		if in.From != "" {
			from, err := time.Parse(time.RFC3339, in.From)
			if err != nil {
				return nil, connectors.Errorf(connectors.CodeInvalid, "from is a time such as 2026-12-01T00:00:00Z, not %q", in.From)
			}
			q.Set("created[gte]", strconv.FormatInt(from.Unix(), 10))
		}
		for n := 0; ; n++ {
			if n == mostPages {
				return nil, connectors.Errorf(connectors.CodeInvalid, "more than %d transactions since %s: start from a later time", mostPages*100, in.From)
			}
			var p page
			if err := x.call(ctx, http.MethodGet, "/v1/balance_transactions", q, "", &p); err != nil {
				return nil, err
			}
			// Only the oldest are given, so only the last pages are kept
			found = append(found, p.Data...)
			if len(found) > limit+100 {
				found, more = found[len(found)-limit:], true
			}
			if !p.HasMore || len(p.Data) == 0 {
				break
			}
			q.Set("starting_after", p.Data[len(p.Data)-1].ID)
		}
		slices.Reverse(found)
		if len(found) > limit {
			found, more = found[:limit], true
		}
	}
	out := payments.BalancePage{Transactions: []payments.BalanceTransaction{}, Cursor: in.After, More: more}
	for _, b := range found {
		out.Transactions = append(out.Transactions, b.ours())
		out.Cursor = b.ID
	}
	return out, nil
}

// invoicePayment finds the payment that paid an invoice, empty for none.
func (x *Session) invoicePayment(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[byID](args)
	if err != nil {
		return nil, err
	}
	if _, err := idPath(in.ID); err != nil {
		return nil, err
	}
	var p struct {
		Data []struct {
			Status  string `json:"status"`
			Payment struct {
				PaymentIntent ref `json:"payment_intent"`
			} `json:"payment"`
		} `json:"data"`
	}
	if err := x.call(ctx, http.MethodGet, "/v1/invoice_payments", url.Values{"invoice": {in.ID}, "limit": {"10"}}, "", &p); err != nil {
		return nil, err
	}
	out := map[string]string{"payment": ""}
	for _, d := range p.Data {
		if d.Status == "paid" && d.Payment.PaymentIntent != "" {
			out["payment"] = string(d.Payment.PaymentIntent)
		}
	}
	return out, nil
}

// paymentInvoice finds the invoice a payment paid: since 2025 a charge no
// longer names it, an invoice payment joins the two.
func (x *Session) paymentInvoice(ctx adapter.Context, args json.RawMessage) (any, error) {
	in, err := decode[byID](args)
	if err != nil {
		return nil, err
	}
	if _, err := idPath(in.ID); err != nil {
		return nil, err
	}
	var p struct {
		Data []struct {
			Invoice ref `json:"invoice"`
		} `json:"data"`
	}
	q := url.Values{"payment[type]": {"payment_intent"}, "payment[payment_intent]": {in.ID}, "limit": {"1"}}
	if err := x.call(ctx, http.MethodGet, "/v1/invoice_payments", q, "", &p); err != nil {
		return nil, err
	}
	out := map[string]string{"invoice": ""}
	if len(p.Data) > 0 {
		out["invoice"] = string(p.Data[0].Invoice)
	}
	return out, nil
}
