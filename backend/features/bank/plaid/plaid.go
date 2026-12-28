// Package plaid is Plaid as a bank.accounts@1 type (forge 83b-1):
// bank.plaid, on Plaid's API with the tenant's own client id and secret,
// sent in headers, never in a URL.
//
//   - signing in: POST /link/token/create with a hosted page; the person
//     signs in to their bank there, so no password of a bank ever reaches
//     Axiom; POST /link/token/get says how it went and
//     /item/public_token/exchange gives the token that is kept. Signing in
//     again renews the same sign-in, since each new one counts.
//   - check: POST /item/get, whose error says that the bank wants its
//     person again.
//   - accounts.list: POST /accounts/get, the balances Plaid holds (it
//     refreshes them itself about once a day; asking the bank for newer
//     ones costs money and is not done).
//   - transactions.sync: POST /transactions/sync.
//
// Only the product Transactions is asked for, which reads. Plaid gives
// money out above zero and what is owed on a card above zero: both are
// turned round here, as the contract says.
//
// Tests run against plaid/plaidsim, never plaid.com.
package plaid

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// TypeID is the connector type.
const TypeID = "bank.plaid"

// Version is the version of Plaid's API the type is written for.
const Version = "2020-09-14"

// History is how many days of lines are asked for: the most Plaid gives.
const History = 730

// PageSize is how many lines a read asks for: at most 500, and few enough
// that a page is written in one batch.
const PageSize = 200

// The hosts of Plaid's two environments.
const (
	Sandbox    = "sandbox"
	Production = "production"
)

var hosts = map[string]string{Sandbox: "https://sandbox.plaid.com", Production: "https://production.plaid.com"}

// SettingsSchema is bank.plaid's settings.
const SettingsSchema = `{"type":"object","properties":{
  "clientId":{"type":"string","title":"Client ID","description":"The client_id of your own Plaid account (dashboard.plaid.com › Developers › Keys)"},
  "secret":{"type":"secret","title":"Secret","description":"The secret on the same page: the Production one, or the Sandbox one to try with made-up banks"},
  "environment":{"type":"string","title":"Which secret it is","enum":["production","sandbox"],"default":"production","description":"production reads real banks, on a free trial too; sandbox only Plaid's made-up ones"}},
  "required":["clientId","secret"]}`

// Type is bank.plaid.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{bank.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema), Group: bank.Group,
		Link: &connectors.Link{
			Title:   "your bank",
			Note:    "Plaid's page opens. You choose your bank there and sign in to it: Axiom never sees your bank's password and can only read.",
			Leaving: "Plaid is told to forget the sign-in.",
		},
		Meta: connectors.Meta{Title: "Plaid", Description: "Reads a person's own bank accounts through their own Plaid account: implements bank.accounts@1, the accounts with their balances and up to two years of what came in and went out, for most banks of the United States and Canada. The person signs in to the bank on Plaid's page; it only reads.", Tags: []string{"bank", "money", "budget", "plaid"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	ClientID    string `json:"clientId"`
	Secret      string `json:"secret"`
	Environment string `json:"environment"`
	AccessToken string `json:"accessToken"`
}

// Options are for tests: BaseURL Plaid's address for every environment,
// HTTP the client.
type Options struct {
	BaseURL string
	HTTP    *http.Client
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Link: linker{o}, Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		x, err := open(conn, o)
		if err != nil {
			return nil, err
		}
		if x.st.AccessToken == "" {
			return nil, connectors.Errorf(connectors.CodeAuth, "sign in to your bank first").NotRetryable()
		}
		return x, nil
	}}
}

// Session is one connection's sign-in at one bank.
type Session struct {
	base string
	st   Settings
	hc   *http.Client
}

func open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid")
		}
	}
	if st.ClientID == "" || st.Secret == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs the client ID and the secret of a Plaid account").NotRetryable()
	}
	if st.Environment == "" {
		st.Environment = Production
	}
	x := &Session{base: hosts[st.Environment], st: st, hc: o.HTTP}
	if o.BaseURL != "" {
		x.base = strings.TrimRight(o.BaseURL, "/")
	}
	if x.base == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "Plaid has no environment %q", st.Environment).NotRetryable()
	}
	if x.hc == nil {
		x.hc = &http.Client{Timeout: 30 * time.Second}
	}
	return x, nil
}

func (x *Session) Close() error { return nil }

// refusal is Plaid's error. Its texts are not passed on: they name ids of
// the person's sign-in.
type refusal struct {
	Type      string `json:"error_type"`
	Code      string `json:"error_code"`
	RequestID string `json:"request_id"`
	status    int
}

func (r *refusal) Error() string { return "plaid: " + r.Type + " " + r.Code }

// again are the errors that a new sign-in at the bank mends.
var again = []string{"ITEM_LOGIN_REQUIRED", "PENDING_EXPIRATION", "PENDING_DISCONNECT", "ACCESS_NOT_GRANTED", "USER_PERMISSION_REVOKED", "USER_ACCOUNT_REVOKED",
	"ITEM_LOCKED", "USER_SETUP_REQUIRED", "INVALID_CREDENTIALS", "INVALID_MFA", "MFA_NOT_SUPPORTED", "NO_ACCOUNTS", "INSUFFICIENT_CREDENTIALS"}

// gone are the errors of a sign-in that Plaid no longer has.
var gone = []string{"ITEM_NOT_FOUND", "INVALID_ACCESS_TOKEN"}

// told is an error as the contract gives it: words a person can act on,
// Plaid's code and its request id, for Plaid's support.
func told(err error) error {
	var r *refusal
	if !errors.As(err, &r) {
		return err
	}
	ref := r.Code
	if r.RequestID != "" {
		ref += ", request " + r.RequestID
	}
	switch {
	case slices.Contains(again, r.Code):
		return connectors.Errorf(connectors.CodeAuth, "your bank asks you to sign in again (%s)", ref).NotRetryable()
	case slices.Contains(gone, r.Code):
		return connectors.Errorf(connectors.CodeAuth, "Plaid no longer has this sign-in: sign in to your bank again (%s)", ref).NotRetryable()
	case r.Code == "INVALID_API_KEYS":
		return connectors.Errorf(connectors.CodeAuth, "Plaid refused the client ID or the secret: check both, and which secret it is (%s)", ref).NotRetryable()
	case r.status == 429 || r.Type == "RATE_LIMIT_EXCEEDED":
		return connectors.Errorf(connectors.CodeRateLimited, "Plaid asks to slow down (%s)", ref)
	case r.Type == "INSTITUTION_ERROR":
		return connectors.Errorf(connectors.CodeUnavailable, "your bank does not answer Plaid at the moment (%s)", ref)
	case r.status >= 500 || r.Type == "API_ERROR" || r.Code == "PRODUCT_NOT_READY":
		return connectors.Errorf(connectors.CodeUnavailable, "Plaid cannot answer at the moment (%s)", ref)
	case r.Code == "UNAUTHORIZED_ENVIRONMENT" || r.Code == "INVALID_PRODUCT" || r.Code == "PRODUCTS_NOT_SUPPORTED":
		return connectors.Errorf(connectors.CodeInvalid, "your Plaid account may not read transactions there yet: look at its trial or production access (%s)", ref).NotRetryable()
	}
	return connectors.Errorf(connectors.CodeInvalid, "Plaid refused it (%s)", ref).NotRetryable()
}

// post sends one request and reads the answer into out.
func (x *Session) post(ctx adapter.Context, path string, body map[string]any, out any) error {
	raw, _ := json.Marshal(body)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, x.base+path, bytes.NewReader(raw))
	if err != nil {
		return connectors.Errorf(connectors.CodeInvalid, "Plaid's address cannot be used")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Plaid-Version", Version)
	r.Header.Set("PLAID-CLIENT-ID", x.st.ClientID)
	r.Header.Set("PLAID-SECRET", x.st.Secret)
	resp, err := x.hc.Do(r)
	if err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Plaid cannot be reached: %v", err)
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Plaid's answer broke off")
	}
	if resp.StatusCode != http.StatusOK {
		e := &refusal{status: resp.StatusCode}
		_ = json.Unmarshal(raw, e)
		if e.Code == "" {
			e.Code = http.StatusText(resp.StatusCode)
		}
		return e
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "Plaid's answer is not readable")
	}
	return nil
}

// Call runs one operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	var out any
	var err error
	switch op {
	case "check":
		out, err = map[string]bool{"ok": true}, x.item(ctx)
	case "accounts.list":
		out, err = x.accounts(ctx)
	case "transactions.sync":
		var in struct{ Cursor string }
		_ = json.Unmarshal(args, &in)
		out, err = x.sync(ctx, in.Cursor)
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "bank.plaid has no operation %q", op)
	}
	if err != nil {
		return nil, told(err)
	}
	return json.Marshal(out)
}

// item asks how the sign-in is; its own error is one.
func (x *Session) item(ctx adapter.Context) error {
	var got struct {
		Item struct {
			Error *refusal `json:"error"`
		} `json:"item"`
	}
	if err := x.post(ctx, "/item/get", map[string]any{"access_token": x.st.AccessToken}, &got); err != nil {
		return err
	}
	if e := got.Item.Error; e != nil && e.Code != "" {
		return e
	}
	return nil
}

type account struct {
	ID       string `json:"account_id"`
	Name     string `json:"name"`
	Official string `json:"official_name"`
	Mask     string `json:"mask"`
	Type     string `json:"type"`
	Subtype  string `json:"subtype"`
	Balances struct {
		Current    json.Number `json:"current"`
		Available  json.Number `json:"available"`
		Currency   string      `json:"iso_currency_code"`
		Unofficial string      `json:"unofficial_currency_code"`
		Updated    string      `json:"last_updated_datetime"`
	} `json:"balances"`
}

// digits is a run of digits long enough to be an account's number.
var digits = regexp.MustCompile(`\d{5,}`)

func (a account) kind() string {
	switch a.Type {
	case "depository":
		switch a.Subtype {
		case "savings", "cd", "money market", "hsa":
			return bank.Savings
		}
		return bank.Checking
	case "credit":
		return bank.CreditCard
	case "loan":
		return bank.Loan
	case "investment", "brokerage":
		return bank.Investment
	}
	return bank.Other
}

// money is one of Plaid's numbers as exact text, turned round when asked;
// empty for none.
func money(n json.Number, negate bool) string {
	if n == "" {
		return ""
	}
	r, err := decimal.Parse(n.String())
	if err != nil {
		return ""
	}
	if negate {
		r.Neg(r)
	}
	return decimal.Text(r, 2)
}

func (x *Session) accounts(ctx adapter.Context) (bank.Accounts, error) {
	var got struct {
		Accounts []account `json:"accounts"`
		Item     struct {
			Institution string   `json:"institution_name"`
			Error       *refusal `json:"error"`
		} `json:"item"`
	}
	if err := x.post(ctx, "/accounts/get", map[string]any{"access_token": x.st.AccessToken}, &got); err != nil {
		return bank.Accounts{}, err
	}
	if e := got.Item.Error; e != nil && slices.Contains(again, e.Code) {
		return bank.Accounts{}, e
	}
	out := bank.Accounts{Bank: got.Item.Institution, Accounts: []bank.Account{}}
	if out.Bank == "" {
		out.Bank = "Your bank"
	}
	for _, a := range got.Accounts {
		k := a.kind()
		owed := k == bank.CreditCard || k == bank.Loan
		name := a.Name
		if name == "" {
			name = a.Official
		}
		if name = digits.ReplaceAllStringFunc(name, func(s string) string { return "…" + s[len(s)-4:] }); name == "" {
			name = "Account"
		}
		b := bank.Account{ID: a.ID, Name: name, Kind: k, Digits: a.Mask, Currency: first(a.Balances.Currency, a.Balances.Unofficial),
			Balance: money(a.Balances.Current, owed), At: a.Balances.Updated}
		if len(b.Digits) > 4 {
			b.Digits = b.Digits[len(b.Digits)-4:]
		}
		if !owed { // what a card may still borrow is not money there is
			b.Available = money(a.Balances.Available, false)
		}
		out.Accounts = append(out.Accounts, b)
	}
	return out, nil
}

func first(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

type line struct {
	ID         string      `json:"transaction_id"`
	Account    string      `json:"account_id"`
	Amount     json.Number `json:"amount"`
	Currency   string      `json:"iso_currency_code"`
	Unofficial string      `json:"unofficial_currency_code"`
	Date       string      `json:"date"`
	Name       string      `json:"name"`
	Original   string      `json:"original_description"`
	Merchant   string      `json:"merchant_name"`
	Pending    bool        `json:"pending"`
	Settles    string      `json:"pending_transaction_id"`
	Category   *struct {
		Primary string `json:"primary"`
	} `json:"personal_finance_category"`
}

func (l line) line() bank.Line {
	out := bank.Line{ID: l.ID, Account: l.Account, Day: l.Date, Amount: money(l.Amount, true), Currency: first(l.Currency, l.Unofficial),
		Description: first(l.Name, l.Original, l.Merchant, "No description"), Merchant: l.Merchant, Pending: l.Pending, Settles: l.Settles}
	if out.Amount == "" {
		out.Amount = "0.00"
	}
	if l.Category != nil && l.Category.Primary != "" { // FOOD_AND_DRINK: Food and drink
		s := strings.ToLower(strings.ReplaceAll(l.Category.Primary, "_", " "))
		out.Category = strings.ToUpper(s[:1]) + s[1:]
	}
	return out
}

// place is a cursor of ours: Plaid's next one, and the one its run of pages
// began with, since Plaid makes a reader begin the run again when lines
// change under it.
type place struct {
	Start string `json:"s,omitempty"`
	Next  string `json:"n,omitempty"`
}

func (p place) String() string {
	if p.Next == "" {
		return ""
	}
	raw, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func placeOf(cursor string) (place, error) {
	var p place
	if cursor == "" {
		return p, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || json.Unmarshal(raw, &p) != nil || p.Next == "" {
		return p, connectors.Errorf(connectors.CodeInvalid, "that is not a cursor of this bank: begin again without one").NotRetryable()
	}
	return p, nil
}

func (x *Session) sync(ctx adapter.Context, cursor string) (bank.Page, error) {
	at, err := placeOf(cursor)
	if err != nil {
		return bank.Page{}, err
	}
	var got struct {
		Added    []line `json:"added"`
		Modified []line `json:"modified"`
		Removed  []struct {
			ID string `json:"transaction_id"`
		} `json:"removed"`
		Next   string `json:"next_cursor"`
		More   bool   `json:"has_more"`
		Status string `json:"transactions_update_status"`
	}
	ask := func(from string) error {
		body := map[string]any{"access_token": x.st.AccessToken, "count": PageSize}
		if from != "" {
			body["cursor"] = from
		}
		return x.post(ctx, "/transactions/sync", body, &got)
	}
	err = ask(at.Next)
	var r *refusal
	if errors.As(err, &r) && r.Code == "TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION" {
		at.Next = at.Start
		err = ask(at.Next)
	}
	if err != nil {
		return bank.Page{}, err
	}
	p := bank.Page{Added: []bank.Line{}, Changed: []bank.Line{}, Removed: []string{}, More: got.More,
		Preparing: got.Status == "NOT_READY" || got.Status == "INITIAL_UPDATE_COMPLETE"}
	for _, l := range got.Added {
		p.Added = append(p.Added, l.line())
	}
	for _, l := range got.Modified {
		p.Changed = append(p.Changed, l.line())
	}
	for _, l := range got.Removed {
		p.Removed = append(p.Removed, l.ID)
	}
	next := place{Start: at.Start, Next: got.Next}
	if !got.More { // the run is over: the next one begins here
		next.Start = got.Next
	}
	p.Cursor = next.String()
	return p, nil
}
