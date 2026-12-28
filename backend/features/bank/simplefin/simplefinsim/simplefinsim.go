// Package simplefinsim is a stand-in for the SimpleFIN Bridge (forge
// 83b-3), written from the protocol, version 2, and the Bridge's guide, so
// bank.simplefin is tested without simplefin.org: POST /simplefin/claim/
// <token>, which works once, and GET <address>/accounts with start-date,
// end-date (left out itself), pending, balances-only and version.
package simplefinsim

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bank and Other are the banks of its two connections.
const (
	Bank  = "First Sample Bank"
	Other = "Second Sample Bank"
)

// Password is in every address it gives: it must be seen nowhere else.
const Password = "sim-password-9f2c"

type object = map[string]any

// Line is a line of an account.
type Line struct {
	ID, Account, Amount, Description string
	Posted, Transacted               time.Time
	Pending                          bool
}

// Simulator is the stand-in: one person with two banks.
type Simulator struct {
	Server *httptest.Server

	mu       sync.Mutex
	n        int
	now      time.Time
	codes    map[string]bool // whether it still works
	users    map[string]bool // whether its address still reads
	lines    []Line
	errs     []object
	status   int
	silent   map[string]bool // accounts that give no lines
	requests []url.Values
	two      bool
}

// New starts a simulator whose day is now, with a checking account, a
// savings account and a card, and lines from a year back.
func New(now time.Time) *Simulator {
	s := &Simulator{now: now, codes: map[string]bool{}, users: map[string]bool{}, silent: map[string]bool{}}
	for i := range 12 {
		s.add(Line{Account: "ACT-1", Amount: fmt.Sprintf("-%d.50", i+3), Description: "SOMETHING " + strconv.Itoa(i), Posted: now.AddDate(0, 0, -30*i-1)})
	}
	s.add(Line{Account: "ACT-1", Amount: "1500", Description: "PAYROLL", Posted: now.AddDate(0, 0, -4)})
	s.Server = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	return s
}

// Close stops it.
func (s *Simulator) Close() { s.Server.Close() }

// Host is where it listens.
func (s *Simulator) Host() string { return strings.TrimPrefix(s.Server.URL, "https://") }

func (s *Simulator) locked(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// Token makes a setup token, as a person does at the Bridge.
func (s *Simulator) Token() (code string) {
	s.locked(func() {
		s.n++
		key := "CODE" + strconv.Itoa(s.n)
		s.codes[key] = true
		code = base64.StdEncoding.EncodeToString([]byte(s.Server.URL + "/simplefin/claim/" + key))
	})
	return code
}

func (s *Simulator) add(l Line) string {
	s.n++
	l.ID = "TRN-" + strconv.Itoa(s.n)
	s.lines = append(s.lines, l)
	return l.ID
}

// Add adds a line, and gives its id.
func (s *Simulator) Add(l Line) (id string) {
	s.locked(func() { id = s.add(l) })
	return id
}

// Set changes a line where it stands.
func (s *Simulator) Set(id string, change func(*Line)) {
	s.locked(func() {
		for i := range s.lines {
			if s.lines[i].ID == id {
				change(&s.lines[i])
			}
		}
	})
}

// Drop takes a line away.
func (s *Simulator) Drop(id string) {
	s.locked(func() { s.lines = slices.DeleteFunc(s.lines, func(l Line) bool { return l.ID == id }) })
}

// Clock moves its day.
func (s *Simulator) Clock(now time.Time) { s.locked(func() { s.now = now }) }

// Says sets the errlist: codes with their messages, of a connection or an
// account when named.
func (s *Simulator) Says(errs ...map[string]any) { s.locked(func() { s.errs = errs }) }

// Status makes every read answer so; 0 ends it.
func (s *Simulator) Status(code int) { s.locked(func() { s.status = code }) }

// Two gives the person a second bank.
func (s *Simulator) Two() { s.locked(func() { s.two = true }) }

// Silent makes an account give no lines, without a word why.
func (s *Simulator) Silent(account string, on bool) { s.locked(func() { s.silent[account] = on }) }

// Requests are the queries of every read so far.
func (s *Simulator) Requests() (out []url.Values) {
	s.locked(func() { out = slices.Clone(s.requests) })
	return out
}

func (s *Simulator) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key, ok := strings.CutPrefix(r.URL.Path, "/simplefin/claim/"); ok && r.Method == http.MethodPost {
		if !s.codes[key] {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.codes[key] = false
		s.users["user-"+key] = true
		fmt.Fprintf(w, "https://user-%s:%s@%s/simplefin\n", key, Password, r.Host)
		return
	}
	if r.URL.Path != "/simplefin/accounts" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	user, pass, _ := r.BasicAuth()
	if s.status != 0 {
		http.Error(w, "no", s.status)
		return
	}
	if !s.users[user] || pass != Password {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	s.requests = append(s.requests, q)
	conns := []object{{"conn_id": "CON-1", "name": Bank, "org_id": "ORG-1", "sfin_url": s.Server.URL}}
	accounts := []object{
		{"id": "ACT-1", "name": "Everyday Checking (4821)", "conn_id": "CON-1", "balance": "1250.4", "available-balance": "1200.00"},
		{"id": "ACT-2", "name": "Online Savings", "conn_id": "CON-1", "balance": "9000.00"},
	}
	if s.two {
		conns = append(conns, object{"conn_id": "CON-2", "name": Other, "org_id": "ORG-2", "sfin_url": s.Server.URL})
		accounts = append(accounts, object{"id": "ACT-3", "name": "Rewards Visa 5555444433332222", "conn_id": "CON-2", "balance": "-410.25", "available-balance": "4000"})
	}
	from, _ := strconv.ParseInt(q.Get("start-date"), 10, 64)
	to, err := strconv.ParseInt(q.Get("end-date"), 10, 64)
	if err != nil {
		to = s.now.Unix() + 1
	}
	if q.Get("balances-only") == "" && to-from > 90*24*3600+1 {
		http.Error(w, "90 days at a time", http.StatusBadRequest)
		return
	}
	for _, a := range accounts {
		a["currency"], a["balance-date"] = "USD", s.now.Unix()
		ts := []object{}
		for _, l := range s.lines {
			if q.Get("balances-only") != "" || l.Account != a["id"] || s.silent[l.Account] {
				continue
			}
			t := object{"id": l.ID, "amount": l.Amount, "description": l.Description, "posted": 0}
			if !l.Transacted.IsZero() {
				t["transacted_at"] = l.Transacted.Unix()
			}
			if l.Pending {
				if q.Get("pending") != "1" {
					continue
				}
				t["pending"] = true
			} else {
				at := l.Posted.Unix()
				if at < from || at >= to {
					continue
				}
				t["posted"] = at
			}
			ts = append(ts, t)
		}
		a["transactions"] = ts
	}
	errs := s.errs
	if errs == nil {
		errs = []object{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(object{"errlist": errs, "connections": conns, "accounts": accounts})
}
