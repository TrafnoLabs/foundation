// Package simplefin is SimpleFIN Bridge as a bank.accounts@1 type (forge
// 83b-3): bank.simplefin, written from the SimpleFIN protocol, version 2
// (https://www.simplefin.org/protocol.html), and the Bridge's guide for
// developers.
//
//   - signing in: the person makes a setup token at the Bridge and pastes
//     it. It is the address of a claim, which works once: POST to it gives
//     an address with a name and a password in it, which is what is kept.
//     No password of a bank ever reaches Axiom.
//   - accounts.list and check: GET /accounts with balances only.
//   - transactions.sync: GET /accounts from a day on. The service has no
//     cursor, so ours holds what was given of the last 90 days, and what is
//     new, changed and gone is worked out against it (sync.go).
//
// The Bridge asks for 24 requests a day at most and gives 90 days at a
// time: a read a day is two requests, and the first one six at most.
//
// A setup token is an address a stranger may have written, so only the
// Bridge's own hosts are ever asked. Tests run against
// simplefin/simplefinsim, never simplefin.org.
package simplefin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// TypeID is the connector type.
const TypeID = "bank.simplefin"

// Page is where a person makes a setup token.
const Page = "https://bridge.simplefin.org/simplefin/create"

// Domain is the only one, with its subdomains, that is ever asked.
const Domain = "simplefin.org"

// Type is bank.simplefin.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{bank.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(`{"type":"object","properties":{}}`), Group: bank.Group,
		Link: &connectors.Link{
			Title:   "SimpleFIN",
			Note:    "You sign in to your bank at SimpleFIN: Axiom never sees your bank's password and can only read.",
			Leaving: "Axiom forgets its key. To take the permission back as well, disable Axiom's token at SimpleFIN.",
			Code: &connectors.LinkCode{
				Title: "Setup token",
				Note:  "Connect your bank at SimpleFIN Bridge, make a setup token there and paste it here. It works once.",
				Page:  Page,
			},
		},
		Meta: connectors.Meta{Title: "SimpleFIN", Description: "Reads a person's own bank accounts through their own SimpleFIN Bridge subscription: implements bank.accounts@1, the accounts with their balances and what came in and went out, for most banks of the United States and Canada. The person signs in to the bank at SimpleFIN and pastes a setup token once; it only reads.", Tags: []string{"bank", "money", "budget", "simplefin"}},
	}
}

// Options are for tests: Host the only host asked in place of the
// Bridge's, HTTP the client, Now the clock.
type Options struct {
	Host string
	HTTP *http.Client
	Now  func() time.Time
}

func (o Options) client() *http.Client {
	hc := &http.Client{Timeout: 60 * time.Second}
	if o.HTTP != nil {
		c := *o.HTTP
		hc = &c
	}
	// A redirect would take the key along to wherever it points
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return hc
}

// allowed tells whether an address is the Bridge's.
func (o Options) allowed(u *url.URL) bool {
	if u.Scheme != "https" {
		return false
	}
	if o.Host != "" {
		return u.Host == o.Host
	}
	h := strings.ToLower(u.Hostname())
	return u.Port() == "" && (h == Domain || strings.HasSuffix(h, "."+Domain))
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	if o.Now == nil {
		o.Now = time.Now
	}
	return adapter.Impl{Type: TypeID,
		Claim: func(ctx adapter.Context, conn adapter.Connection, code string) (string, string, error) {
			return claim(ctx, o, code)
		},
		Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
			var st struct {
				AccessToken string `json:"accessToken"`
			}
			if len(conn.Settings) > 0 {
				if err := json.Unmarshal(conn.Settings, &st); err != nil {
					return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid")
				}
			}
			if st.AccessToken == "" {
				return nil, connectors.Errorf(connectors.CodeAuth, "paste a setup token from SimpleFIN first").NotRetryable()
			}
			return open(o, st.AccessToken)
		}}
}

// spent is what a claim that is refused says: the protocol asks that the
// person is told that somebody else may have used it.
const spent = "SimpleFIN does not take this setup token: it was used before, or it is not one. Make another there and paste that. If you never used this one, somebody else may have, so disable it at SimpleFIN"

// claim trades a setup token for the address that is kept.
func claim(ctx adapter.Context, o Options, code string) (string, string, error) {
	bad := connectors.Errorf(connectors.CodeInvalid, "that is not a setup token of SimpleFIN: copy the whole of it, and nothing else").NotRetryable()
	code = strings.Join(strings.Fields(code), "")
	raw, err := base64.StdEncoding.DecodeString(code)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(code); err != nil {
			return "", "", bad
		}
	}
	at, err := url.Parse(strings.TrimSpace(string(raw)))
	if err != nil || !o.allowed(at) {
		return "", "", bad
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, at.String(), nil)
	if err != nil {
		return "", "", bad
	}
	resp, err := o.client().Do(r)
	if err != nil {
		return "", "", unreachable(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound:
		return "", "", connectors.Errorf(connectors.CodeInvalid, spent).NotRetryable()
	case resp.StatusCode != http.StatusOK:
		return "", "", status(resp.StatusCode)
	case err != nil:
		return "", "", connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN's answer broke off, and the setup token is spent: make another there").NotRetryable()
	}
	access := strings.TrimSpace(string(body))
	x, err := open(o, access)
	if err != nil {
		return "", "", connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN gave no address to read from: make another setup token there").NotRetryable()
	}
	// The token is spent: whatever goes wrong now, what it gave is kept
	name := "SimpleFIN"
	if set, err := x.get(ctx, url.Values{"balances-only": {"1"}}); err == nil {
		if as := set.list(); len(as.Accounts) > 0 {
			name = as.Bank
		}
	}
	return access, name, nil
}

// Session is one connection's address at the Bridge.
type Session struct {
	o          Options
	hc         *http.Client
	base       url.URL // without the name and the password
	user, pass string
	last       *seen // the last answer, for the next page of the same read
}

func open(o Options, access string) (*Session, error) {
	u, err := url.Parse(access)
	if err != nil || !o.allowed(u) || u.User == nil {
		return nil, connectors.Errorf(connectors.CodeAuth, "SimpleFIN's key cannot be read: paste a new setup token").NotRetryable()
	}
	x := &Session{o: o, hc: o.client(), user: u.User.Username(), base: *u}
	x.pass, _ = u.User.Password()
	x.base.User, x.base.RawQuery, x.base.Fragment = nil, "", ""
	return x, nil
}

// Close drops what was kept for a next page.
func (x *Session) Close() error {
	x.last = nil
	return nil
}

// unreachable is a request that got no answer, without its address, which
// may hold a token.
func unreachable(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN cannot be reached: %v", err)
}

// status is an answer that is not 200 as the contract gives it.
func status(code int) error {
	switch code {
	case http.StatusPaymentRequired:
		return connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN asks for payment before it gives more: look at your subscription there")
	case http.StatusForbidden, http.StatusUnauthorized:
		return revoked()
	case http.StatusTooManyRequests:
		return connectors.Errorf(connectors.CodeRateLimited, "SimpleFIN was asked too often today")
	}
	return connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN cannot answer at the moment (%d)", code)
}

func revoked() error {
	return connectors.Errorf(connectors.CodeAuth, "SimpleFIN no longer lets Axiom read: make a new setup token there and paste it").NotRetryable()
}

// The Account Set of the protocol.
type accountSet struct {
	Errlist []struct {
		Code    string `json:"code"`
		Msg     string `json:"msg"`
		Conn    string `json:"conn_id"`
		Account string `json:"account_id"`
	} `json:"errlist"`
	Errors      []string `json:"errors"` // what version 1 said in its place
	Connections []struct {
		ID   string `json:"conn_id"`
		Name string `json:"name"`
	} `json:"connections"`
	Accounts []account `json:"accounts"`
}

type account struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Conn      string `json:"conn_id"`
	Currency  string `json:"currency"`
	Balance   string `json:"balance"`
	Available string `json:"available-balance"`
	At        int64  `json:"balance-date"`
	Org       struct {
		Name string `json:"name"`
	} `json:"org"` // version 1
	Transactions []struct {
		ID          string `json:"id"`
		Posted      int64  `json:"posted"`
		Transacted  int64  `json:"transacted_at"`
		Amount      string `json:"amount"`
		Description string `json:"description"`
		Pending     bool   `json:"pending"`
	} `json:"transactions"`
}

// get reads the Account Set. An error of the whole sign-in is one.
func (x *Session) get(ctx adapter.Context, q url.Values) (*accountSet, error) {
	u := x.base
	u.Path = strings.TrimRight(u.Path, "/") + "/accounts"
	q.Set("version", "2")
	u.RawQuery = q.Encode()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "SimpleFIN's address cannot be used").NotRetryable()
	}
	r.SetBasicAuth(x.user, x.pass)
	resp, err := x.hc.Do(r)
	if err != nil {
		return nil, unreachable(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, status(resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN's answer broke off")
	}
	var set accountSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "SimpleFIN's answer is not readable")
	}
	for i := range set.Errlist {
		set.Errlist[i].Msg = x.plain(set.Errlist[i].Msg)
		if set.Errlist[i].Code == "gen.auth" {
			return nil, revoked()
		}
	}
	for i := range set.Errors {
		set.Errors[i] = x.plain(set.Errors[i])
	}
	return &set, nil
}

// plain is a message of the service as a person may be shown it: one line,
// not long, and without the key should it ever be in it.
func (x *Session) plain(s string) string {
	for _, k := range []string{x.pass, x.user} {
		if len(k) > 3 {
			s = strings.ReplaceAll(s, k, "…")
		}
	}
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) && !unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 240 {
		s = string(r[:239]) + "…"
	}
	return s
}

func (s *accountSet) bank(conn string) string {
	for _, c := range s.Connections {
		if c.ID == conn {
			return c.Name
		}
	}
	return ""
}

var (
	digits = regexp.MustCompile(`\d{4,}`)
	// A number at the end of a name, in brackets or after dots, stars or x's
	numbered = regexp.MustCompile(`(?:[\s\-–:(\[.…•*#]|\b[xX]+)*\d{4,}[\])\s]*$`)
	numeric  = regexp.MustCompile(`^[+-]?\d{1,15}(\.\d{1,8})?$`)
	iso      = regexp.MustCompile(`^[A-Z]{3}$`)
)

// money is one of the service's amounts as exact text, "" for none.
func money(s string) string {
	s = strings.TrimSpace(s)
	if !numeric.MatchString(s) {
		return ""
	}
	r, err := decimal.Parse(s)
	if err != nil {
		return ""
	}
	return decimal.Text(r, 2)
}

// currency is an ISO code, "" for the address of a currency of its own.
func currency(s string) string {
	if iso.MatchString(s) {
		return s
	}
	return ""
}

// kinds are the words an account's name says its kind with: the service
// gives none. The first that fits counts, so a savings account beats an
// "everyday credit union".
var kinds = []struct {
	kind  string
	words *regexp.Regexp
}{
	{bank.Loan, regexp.MustCompile(`(?i)\b(loan|mortgage|heloc|line of credit)\b`)},
	{bank.Savings, regexp.MustCompile(`(?i)\b(savings?|money market|cds?|certificate|hsa)\b`)},
	{bank.Checking, regexp.MustCompile(`(?i)\b(checking|spending|chequing|debit)\b`)},
	{bank.CreditCard, regexp.MustCompile(`(?i)\b(credit card|credit|card|visa|mastercard|amex)\b`)},
	{bank.Investment, regexp.MustCompile(`(?i)\b(invest\w*|brokerage|401k|401\(k\)|ira|roth)\b`)},
}

// nameOf is an account's name without the number at its end, and any other
// number in it cut to its last four digits.
func nameOf(s string) string {
	if n := strings.TrimSpace(numbered.ReplaceAllString(s, "")); n != "" {
		s = n
	}
	return digits.ReplaceAllStringFunc(s, func(n string) string { return "…" + n[len(n)-4:] })
}

func kindOf(name string) string {
	for _, k := range kinds {
		if k.words.MatchString(name) {
			return k.kind
		}
	}
	return bank.Other
}

// list is the set as the contract's accounts.
func (s *accountSet) list() bank.Accounts {
	out := bank.Accounts{Accounts: []bank.Account{}, Notes: s.notes()}
	names := []string{}
	for _, c := range s.Connections {
		if c.Name != "" {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		for _, a := range s.Accounts {
			if n := a.Org.Name; n != "" && (len(names) == 0 || names[len(names)-1] != n) {
				names = append(names, n)
			}
		}
	}
	switch {
	case len(names) == 0:
		out.Bank = "SimpleFIN"
	case len(names) <= 3:
		out.Bank = strings.Join(names, ", ")
	default:
		out.Bank = strings.Join(names[:2], ", ") + " and " + strconv.Itoa(len(names)-2) + " more"
	}
	for _, a := range s.Accounts {
		b := bank.Account{ID: a.ID, Kind: kindOf(a.Name), Currency: currency(a.Currency), Balance: money(a.Balance)}
		if d := digits.FindAllString(a.Name, -1); len(d) > 0 {
			b.Digits = d[len(d)-1][len(d[len(d)-1])-4:]
		}
		// The last digits are told beside the name, so they leave it
		b.Name = nameOf(a.Name)
		if b.Name == "" {
			b.Name = "Account"
		}
		if of := s.bank(a.Conn); of != "" && len(s.Connections) > 1 {
			b.Name = of + ": " + b.Name
		}
		if b.Kind != bank.CreditCard && b.Kind != bank.Loan { // what a card may still borrow is not money there is
			b.Available = money(a.Available)
		}
		if a.At > 0 {
			b.At = time.Unix(a.At, 0).UTC().Format(time.RFC3339)
		}
		out.Accounts = append(out.Accounts, b)
	}
	return out
}

// notes are the service's messages for its person: which bank they are
// about, and what mends one that wants them again. Those meant for whoever
// writes a program are not among them.
func (s *accountSet) notes() []string {
	out := []string{}
	add := func(of, msg, then string) {
		if msg == "" && then == "" {
			return
		}
		if of == "" {
			of = "SimpleFIN"
		}
		if msg != "" {
			of += ": " + strings.TrimRight(msg, ". ") + "."
		}
		if then != "" {
			of += " " + then
		}
		out = append(out, of)
	}
	for _, e := range s.Errlist {
		switch {
		case e.Code == "gen.api":
		case e.Code == "con.auth":
			add(s.bank(e.Conn), e.Msg, "Sign in to this bank again at SimpleFIN: nothing needs to be changed here.")
		default:
			of := s.bank(e.Conn)
			for _, a := range s.Accounts {
				if of == "" && e.Account != "" && a.ID == e.Account {
					of = s.bank(a.Conn)
				}
			}
			add(of, e.Msg, "")
		}
	}
	if len(s.Errlist) == 0 {
		for _, m := range s.Errors {
			add("", m, "")
		}
	}
	return out
}

// Call runs one operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check", "accounts.list":
		set, err := x.get(ctx, url.Values{"balances-only": {"1"}})
		if err != nil {
			return nil, err
		}
		if op == "check" {
			return json.Marshal(map[string]bool{"ok": true})
		}
		return json.Marshal(set.list())
	case "transactions.sync":
		var in struct{ Cursor string }
		_ = json.Unmarshal(args, &in)
		p, err := x.sync(ctx, in.Cursor)
		if err != nil {
			return nil, err
		}
		return json.Marshal(p)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "bank.simplefin has no operation %q", op)
}
