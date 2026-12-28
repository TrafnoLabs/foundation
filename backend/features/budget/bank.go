package budget

import (
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// What a bank gave becomes a budget's own records here (forge 83b-1). A
// bank's ids are never records' ids: they are of another service's making
// and a line's changes when it settles. A record's id is made from the bank
// connected and the id its line first came under, so a page read twice, or
// read again from the beginning, makes nothing a second time.

// KeptAccount is an account as the budget keeps it.
type KeptAccount struct {
	ID        string `json:"id"` // the record's
	OutsideID string `json:"outsideId"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Digits    string `json:"digits"`
	Currency  string `json:"currency"`
	Balance   string `json:"balance"`
	Available string `json:"available"`
	At        string `json:"at"`
	Skipped   bool   `json:"skipped"` // its lines are not kept
}

// KeptLine is a line of an account as the budget keeps it.
type KeptLine struct {
	ID          string `json:"id"` // the record's
	OutsideID   string `json:"outsideId"`
	Account     string `json:"account"` // the account's record
	Day         string `json:"day"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
	Merchant    string `json:"merchant"`
	Category    string `json:"category"`
	Pending     bool   `json:"pending"`
	// Files are the files that hold it (forge 83b-4), and FromFile says that
	// no connection gave it.
	Files    []string `json:"files"`
	FromFile bool     `json:"fromFile"`
}

// Write is one record to make, change or delete, as Write records takes it.
type Write struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"values,omitempty"`
	Set    map[string]any `json:"set,omitempty"`
	Delete bool           `json:"delete,omitempty"`
}

// OutsideRecord is the record id of what a connected bank calls outside.
func OutsideRecord(bankID, outside string) string {
	sum := sha256.Sum256([]byte(outside))
	return bankID + "_" + strings.ToLower(base32.HexEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:15]))
}

// longest is how much of a bank's text is kept.
const longest = 300

func text(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if r := []rune(s); len(r) > longest {
		s = string(r[:longest])
	}
	return s
}

func cents(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	r, err := decimal.Parse(s)
	if err != nil {
		return "", err
	}
	return decimal.String(decimal.Round(r, 2, decimal.HalfUp), 2), nil
}

// diff is the fields of now that differ from what was kept, a nil value
// clearing one; empty ones are left out of a new record.
func diff(was, now map[string]any) map[string]any {
	set := map[string]any{}
	for k, v := range now {
		switch old, had := was[k]; {
		case was == nil && (v == "" || v == false):
		case !had || old != v:
			if v == "" {
				v = nil
			}
			set[k] = v
		}
	}
	return set
}

func (a KeptAccount) fields() map[string]any {
	return map[string]any{"outsideId": a.OutsideID, "name": a.Name, "kind": a.Kind, "digits": a.Digits, "currency": a.Currency, "balance": a.Balance, "available": a.Available, "at": a.At}
}

func (l KeptLine) fields() map[string]any {
	return map[string]any{"outsideId": l.OutsideID, "account": l.Account, "day": l.Day, "amount": l.Amount, "description": l.Description, "merchant": l.Merchant, "category": l.Category, "pending": l.Pending, "fromFile": l.FromFile}
}

// FoldAccounts brings the accounts kept of a connected bank in step with
// those it gave. One it no longer gives stays, with its lines.
func FoldAccounts(bankID string, given []bank.Account, had []KeptAccount) ([]Write, error) {
	kept := map[string]KeptAccount{}
	for _, a := range had {
		kept[a.OutsideID] = a
	}
	var out []Write
	for _, g := range given {
		if g.ID == "" {
			return nil, fmt.Errorf("the bank gave an account with no id")
		}
		now := KeptAccount{OutsideID: g.ID, Name: text(g.Name), Kind: g.Kind, Digits: text(g.Digits), Currency: g.Currency, At: g.At}
		if len(now.Digits) > 4 { // never a whole number, whatever was given
			now.Digits = now.Digits[len(now.Digits)-4:]
		}
		var err error
		if now.Balance, err = cents(g.Balance); err != nil {
			return nil, fmt.Errorf("the bank gave a balance that is no amount")
		}
		if now.Available, err = cents(g.Available); err != nil {
			return nil, fmt.Errorf("the bank gave a balance that is no amount")
		}
		if was, ok := kept[g.ID]; ok {
			if set := diff(was.fields(), now.fields()); len(set) > 0 {
				out = append(out, Write{ID: was.ID, Set: set})
			}
			continue
		}
		now.ID = OutsideRecord(bankID, g.ID)
		kept[g.ID] = now
		out = append(out, Write{ID: now.ID, Values: diff(nil, now.fields())})
	}
	return out, nil
}

// Asked is every id a page names, whose lines FoldLines must be given as
// they are kept.
func Asked(p bank.Page) []string {
	ids := slices.Clone(p.Removed)
	for _, l := range slices.Concat(p.Added, p.Changed) {
		ids = append(ids, l.ID)
		if l.Settles != "" {
			ids = append(ids, l.Settles)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// FoldLines is what a page of a bank's lines changes: had are the lines
// kept already of those the page names, and skipped the accounts (their
// records) whose lines are not kept. A line that settles a pending one takes
// its record over, so what a person said of it stays; a pending line that
// was dropped is deleted. A line that a file brought in earlier is the
// same as one the bank gives when its account and amount are, a few days
// apart: it takes the bank's id, and keeps its record. had holds the lines
// of files around the page's days too.
func FoldLines(bankID string, p bank.Page, had []KeptLine, skipped []string) ([]Write, error) {
	kept := map[string]*KeptLine{} // by the bank's id
	was := map[string]map[string]any{}
	files := map[string]int{} // how many files held each
	filed := filedLines(had)
	for _, l := range had {
		kept[l.OutsideID] = &l
		was[l.ID] = l.fields()
		files[l.ID] = len(l.Files)
	}
	var order []string // the records touched, in order
	now := map[string]*KeptLine{}
	var dropped []string // from a file, and the bank's under another record
	touch := func(l *KeptLine) {
		if now[l.ID] == nil {
			order = append(order, l.ID)
		}
		now[l.ID] = l
	}
	for _, g := range slices.Concat(p.Added, p.Changed) {
		if g.ID == "" {
			return nil, fmt.Errorf("the bank gave a line with no id")
		}
		account := OutsideRecord(bankID, g.Account)
		if slices.Contains(skipped, account) {
			continue
		}
		if _, err := ParseDay(g.Day); err != nil {
			return nil, fmt.Errorf("the bank gave a line with no day")
		}
		amount, err := cents(g.Amount)
		if err != nil || amount == "" {
			return nil, fmt.Errorf("the bank gave a line that has no amount")
		}
		l := kept[g.ID]
		if old := kept[g.Settles]; l == nil && g.Settles != "" && old != nil {
			l = old
			delete(kept, g.Settles)
		}
		if !g.Pending && (l == nil || l.Pending) {
			// One from a file is this one: it is taken over, or it goes
			// when a pending line's record stays instead
			if f := filed.take(account, amount, g.Day); f != nil && l == nil {
				f = kept[f.OutsideID]
				delete(kept, f.OutsideID)
				l, f.FromFile = f, false
			} else if f != nil {
				l.Files = f.Files
				dropped = append(dropped, f.ID)
			}
		}
		if l == nil {
			l = &KeptLine{ID: OutsideRecord(bankID, g.ID)}
		}
		l.OutsideID, l.Account, l.Day, l.Amount, l.Pending = g.ID, account, g.Day, amount, g.Pending
		l.Description, l.Merchant, l.Category = text(g.Description), text(g.Merchant), text(g.Category)
		kept[g.ID] = l
		touch(l)
	}
	gone := map[string]bool{}
	for _, id := range p.Removed {
		// One that settled is known under its new id by now, and stays
		if l := kept[id]; l != nil {
			gone[l.ID] = true
			touch(l)
		}
	}
	var out []Write
	for _, id := range order {
		l, before := now[id], was[id]
		switch {
		case gone[id] && before != nil:
			out = append(out, Write{ID: id, Delete: true})
		case gone[id]: // came and went on one page
		case before == nil:
			out = append(out, Write{ID: id, Values: diff(nil, l.fields())})
		default:
			set := diff(before, l.fields())
			if len(l.Files) != files[id] {
				set["files"] = l.Files
			}
			if len(set) > 0 {
				out = append(out, Write{ID: id, Set: set})
			}
		}
	}
	for _, id := range dropped {
		out = append(out, Write{ID: id, Delete: true})
	}
	return out, nil
}
