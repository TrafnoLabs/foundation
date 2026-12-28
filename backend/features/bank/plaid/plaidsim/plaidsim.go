// Package plaidsim is a stand-in for Plaid's API (forge 83b-1), written
// from Plaid's documentation, so bank.plaid is tested without plaid.com:
// /link/token/create and /link/token/get with a hosted page,
// /item/public_token/exchange, /item/get, /item/remove, /accounts/get and
// /transactions/sync, with Plaid's shapes, signs (money out above zero) and
// error bodies (HTTP 400 with error_type and error_code).
package plaidsim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The keys the simulator accepts.
const (
	ClientID = "plaid-test-client"
	Secret   = "plaid-test-secret"
)

// Bank is the name of the bank every person signs in to.
const Bank = "First Platypus Bank"

type object = map[string]any

type change struct {
	op string // added, modified or removed
	t  object
}

type page struct {
	finished, renews bool
	public           string
	back             string
}

// Simulator is the stand-in: one bank, every sign-in reading its accounts.
type Simulator struct {
	Server *httptest.Server

	mu       sync.Mutex
	n        int
	pages    map[string]*page
	publics  map[string]bool
	tokens   map[string]bool
	accounts []object
	changes  []change
	last     map[string]object
	failure  string // the error code every read of the item gives
	throttle bool
	mutate   bool // the next page after a first one says that lines changed
	bodies   []string
}

// New starts a simulator with a checking account, a savings account and a
// card, and two weeks of lines.
func New() *Simulator {
	s := &Simulator{pages: map[string]*page{}, publics: map[string]bool{}, tokens: map[string]bool{}, last: map[string]object{}}
	acc := func(id, name, typ, sub, mask string, current, available any) object {
		return object{"account_id": id, "name": name, "official_name": name + " Account", "type": typ, "subtype": sub, "mask": mask,
			"balances": object{"current": current, "available": available, "limit": nil, "iso_currency_code": "USD", "unofficial_currency_code": nil}}
	}
	s.accounts = []object{
		acc("acc1", "Plaid Checking 0011223344", "depository", "checking", "0000", json.Number("110.1"), 100),
		acc("acc2", "Plaid Saving", "depository", "savings", "1111", 210, nil),
		acc("acc3", "Plaid Credit Card", "credit", "credit card", "3333", json.Number("410.25"), nil),
	}
	for i := range 14 {
		s.add(object{"amount": json.Number(fmt.Sprintf("%d.5", i+3)), "name": "SOMETHING " + strconv.Itoa(i), "date": fmt.Sprintf("2027-01-%02d", i+1), "pending": false})
	}
	s.add(object{"amount": json.Number("-1500"), "name": "PAYROLL", "date": "2027-01-04", "pending": false, "merchant_name": nil,
		"personal_finance_category": object{"primary": "INCOME", "detailed": "INCOME_WAGES"}})
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Close stops it.
func (s *Simulator) Close() { s.Server.Close() }

// Settings are a connection's settings with the accepted keys.
func (s *Simulator) Settings(token string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"clientId": ClientID, "secret": Secret, "environment": "sandbox", "accessToken": token})
	return raw
}

func (s *Simulator) add(t object) string {
	s.n++
	id := "tx" + strconv.Itoa(s.n)
	usual := object{"account_id": "acc1", "iso_currency_code": "USD", "unofficial_currency_code": nil, "pending_transaction_id": nil, "merchant_name": "Someone",
		"personal_finance_category": object{"primary": "FOOD_AND_DRINK", "detailed": "FOOD_AND_DRINK_COFFEE"}}
	for k, v := range usual {
		if _, ok := t[k]; !ok {
			t[k] = v
		}
	}
	t["transaction_id"] = id
	s.last[id] = t
	s.changes = append(s.changes, change{"added", t})
	return id
}

// Spend posts a payment of amount from the checking account.
func (s *Simulator) Spend(amount, name string, pending bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(object{"amount": json.Number(amount), "name": name, "date": "2027-01-20", "pending": pending})
}

func (s *Simulator) removed(id string) {
	s.changes = append(s.changes, change{"removed", object{"transaction_id": id, "account_id": "acc1"}})
	delete(s.last, id)
}

// Settle settles a pending payment: Plaid removes it and adds another that
// names it.
func (s *Simulator) Settle(id, amount string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.last[id]
	s.removed(id)
	s.add(object{"amount": json.Number(amount), "name": was["name"], "date": "2027-01-21", "pending": false, "pending_transaction_id": id})
}

// Change changes a payment's amount.
func (s *Simulator) Change(id, amount string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := object{}
	for k, v := range s.last[id] {
		t[k] = v
	}
	t["amount"] = json.Number(amount)
	s.last[id] = t
	s.changes = append(s.changes, change{"modified", t})
}

// Drop takes a payment away.
func (s *Simulator) Drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed(id)
}

// Fail makes every read of the item give an error code, "" for none.
func (s *Simulator) Fail(code string) { s.mu.Lock(); defer s.mu.Unlock(); s.failure = code }

// Throttle makes every request too many.
func (s *Simulator) Throttle(on bool) { s.mu.Lock(); defer s.mu.Unlock(); s.throttle = on }

// Mutate makes the next page that goes on from another say that lines
// changed meanwhile.
func (s *Simulator) Mutate() { s.mu.Lock(); defer s.mu.Unlock(); s.mutate = true }

// Finish is the person finishing on the hosted page; it gives where their
// browser is sent.
func (s *Simulator) Finish(url string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pages[url[strings.LastIndex(url, "/")+1:]]
	p.finished = true
	if p.renews {
		s.failure = ""
	} else {
		s.n++
		p.public = "public-sandbox-" + strconv.Itoa(s.n)
		s.publics[p.public] = true
	}
	return p.back
}

// Items is how many sign-ins it holds.
func (s *Simulator) Items() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.tokens) }

// Bodies are the requests it got, each with its path before it.
func (s *Simulator) Bodies() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.bodies, "\n")
}

func (s *Simulator) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	refuse := func(typ, code string) {
		status := 400
		if typ == "RATE_LIMIT_EXCEEDED" {
			status = 429
		}
		answer(status, object{"error_type": typ, "error_code": code, "error_message": "details about item it-123", "display_message": nil, "request_id": "req1"})
	}
	var in struct {
		AccessToken string `json:"access_token"`
		LinkToken   string `json:"link_token"`
		PublicToken string `json:"public_token"`
		Cursor      string `json:"cursor"`
		Count       int    `json:"count"`
		ClientName  string `json:"client_name"`
		Products    []string
		User        struct {
			ID string `json:"client_user_id"`
		}
		Hosted *struct {
			Back string `json:"completion_redirect_uri"`
		} `json:"hosted_link"`
	}
	var body json.RawMessage
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || json.Unmarshal(body, &in) != nil {
		refuse("INVALID_REQUEST", "INVALID_BODY")
		return
	}
	s.bodies = append(s.bodies, r.URL.Path+" "+string(body))
	if r.Header.Get("PLAID-CLIENT-ID") != ClientID || r.Header.Get("PLAID-SECRET") != Secret {
		refuse("INVALID_INPUT", "INVALID_API_KEYS")
		return
	}
	if s.throttle {
		refuse("RATE_LIMIT_EXCEEDED", "TRANSACTIONS_LIMIT")
		return
	}
	if in.AccessToken != "" && !s.tokens[in.AccessToken] {
		refuse("INVALID_INPUT", "INVALID_ACCESS_TOKEN")
		return
	}
	var fault any
	if s.failure != "" {
		fault = object{"error_type": "ITEM_ERROR", "error_code": s.failure, "error_message": "the login details of this item have changed"}
	}
	item := object{"item_id": "it-123", "institution_id": "ins_109508", "institution_name": Bank, "error": fault}
	switch r.URL.Path {
	case "/link/token/create":
		if in.ClientName == "" || in.User.ID == "" || in.Hosted == nil || (in.AccessToken == "") != slices.Equal(in.Products, []string{"transactions"}) {
			refuse("INVALID_REQUEST", "MISSING_FIELDS")
			return
		}
		s.n++
		t := "link-sandbox-" + strconv.Itoa(s.n)
		s.pages[t] = &page{renews: in.AccessToken != "", back: in.Hosted.Back}
		answer(200, object{"link_token": t, "hosted_link_url": "https://secure.plaid.test/hl/" + t, "expiration": "2027-01-20T12:00:00Z"})
	case "/link/token/get":
		p := s.pages[in.LinkToken]
		if p == nil {
			refuse("INVALID_INPUT", "INVALID_LINK_TOKEN")
			return
		}
		sessions := []object{}
		if p.finished {
			results := object{"item_add_results": []object{}}
			if p.public != "" {
				results["item_add_results"] = []object{{"public_token": p.public, "accounts": []object{}, "institution": object{"name": Bank, "institution_id": "ins_109508"}}}
			}
			sessions = append(sessions, object{"link_session_id": "ls1", "started_at": "2027-01-20T10:00:00Z", "finished_at": "2027-01-20T10:02:00Z", "results": results})
		}
		answer(200, object{"link_token": in.LinkToken, "link_sessions": sessions})
	case "/item/public_token/exchange":
		if !s.publics[in.PublicToken] {
			refuse("INVALID_INPUT", "INVALID_PUBLIC_TOKEN")
			return
		}
		delete(s.publics, in.PublicToken)
		s.n++
		t := "access-sandbox-" + strconv.Itoa(s.n)
		s.tokens[t] = true
		answer(200, object{"access_token": t, "item_id": "it-123"})
	case "/item/get":
		answer(200, object{"item": item})
	case "/item/remove":
		delete(s.tokens, in.AccessToken)
		answer(200, object{"request_id": "req1"})
	case "/accounts/get":
		if s.failure != "" {
			refuse("ITEM_ERROR", s.failure)
			return
		}
		answer(200, object{"accounts": s.accounts, "item": item})
	case "/transactions/sync":
		if s.failure != "" {
			refuse("ITEM_ERROR", s.failure)
			return
		}
		at := 0
		if in.Cursor != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(in.Cursor, "cur-"))
			if err != nil || n > len(s.changes) {
				refuse("INVALID_INPUT", "INVALID_FIELD")
				return
			}
			at = n
			if s.mutate {
				s.mutate = false
				refuse("TRANSACTIONS_ERROR", "TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION")
				return
			}
		}
		to := min(at+min(max(in.Count, 1), 6), len(s.changes)) // small pages, whatever is asked
		out := map[string][]object{"added": {}, "modified": {}, "removed": {}}
		for _, c := range s.changes[at:to] {
			out[c.op] = append(out[c.op], c.t)
		}
		answer(200, object{"added": out["added"], "modified": out["modified"], "removed": out["removed"], "next_cursor": "cur-" + strconv.Itoa(to),
			"has_more": to < len(s.changes), "transactions_update_status": "HISTORICAL_UPDATE_COMPLETE"})
	default:
		refuse("INVALID_REQUEST", "UNKNOWN_PATH")
	}
}
