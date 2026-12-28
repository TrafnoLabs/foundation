// Package bank is the contract for services that let a person read their
// own bank accounts (forge 83b-1): bank.accounts@1, which the Bank test
// server (bank/banktest) and Plaid (bank/plaid) implement, so that a
// budget reads every bank the same way.
//
// It only reads. No operation moves money, and none gives a full account
// number: bank/contracttest refuses a type that would.
package bank

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract's reference, and the group of its tenant connections.
const (
	ContractID  = "bank.accounts"
	ContractRef = "bank.accounts@1"
	Group       = "bank"
)

// Kinds of an account.
const (
	Checking   = "checking"
	Savings    = "savings"
	CreditCard = "creditCard"
	Loan       = "loan"
	Investment = "investment"
	Other      = "other"
)

// Account is an account at a bank. Amounts are exact decimals as text.
// Balance is what is in it, and for a credit card or a loan what is owed,
// below zero.
type Account struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Digits    string `json:"digits,omitempty"` // the last four at most
	Currency  string `json:"currency,omitempty"`
	Balance   string `json:"balance,omitempty"`
	Available string `json:"available,omitempty"`
	At        string `json:"at,omitempty"` // when the bank gave the balance, RFC 3339
}

// Line is one line of an account: money in above zero, money out below.
type Line struct {
	ID          string `json:"id"`
	Account     string `json:"account"`
	Day         string `json:"day"` // YYYY-MM-DD
	Amount      string `json:"amount"`
	Currency    string `json:"currency,omitempty"`
	Description string `json:"description"`
	Merchant    string `json:"merchant,omitempty"`
	Category    string `json:"category,omitempty"`
	Pending     bool   `json:"pending,omitempty"`
	// Settles is the id of the pending line this one takes the place of.
	Settles string `json:"settles,omitempty"`
}

// Accounts is accounts.list's result.
type Accounts struct {
	Bank     string    `json:"bank"`
	Accounts []Account `json:"accounts"`
	// Notes are what the service says its person should know or do, such as
	// signing in again to one of several banks, while the rest is read.
	Notes []string `json:"notes,omitempty"`
}

// Page is transactions.sync's result: what is new, changed and gone since
// the cursor, and the cursor to ask with next. More is set while there is
// another page now, and Preparing while the service still fetches what
// came before the sign-in, so asking again soon gives more.
type Page struct {
	Added     []Line   `json:"added"`
	Changed   []Line   `json:"changed"`
	Removed   []string `json:"removed"`
	Cursor    string   `json:"cursor"`
	More      bool     `json:"more"`
	Preparing bool     `json:"preparing"`
}

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

// AccountSchema is an account's JSON Schema.
const AccountSchema = `{"type":"object","description":"An account at the bank","properties":{
  "id":{"type":"string","description":"The service's id of it, the same each time"},
  "name":{"type":"string","description":"What the bank or its owner calls it"},
  "kind":{"type":"string","enum":["checking","savings","creditCard","loan","investment","other"],"description":"What kind it is"},
  "digits":{"type":"string","description":"The last digits of its number, four at most; never the whole number"},
  "currency":{"type":"string","description":"Its currency, ISO 4217"},
  "balance":{"type":"string","description":"What is in it, as an exact decimal; what is owed on a card or a loan is below zero"},
  "available":{"type":"string","description":"What can be spent now, as an exact decimal, when the bank says"},
  "at":{"type":"string","description":"When the bank gave the balance, RFC 3339"}},"required":["id","name","kind"]}`

// LineSchema is a line's JSON Schema.
const LineSchema = `{"type":"object","description":"A line of an account","properties":{
  "id":{"type":"string","description":"The service's id of it"},
  "account":{"type":"string","description":"The account's id"},
  "day":{"type":"string","description":"The day it counts for, YYYY-MM-DD"},
  "amount":{"type":"string","description":"An exact decimal: money in above zero, money out below"},
  "currency":{"type":"string","description":"Its currency, ISO 4217"},
  "description":{"type":"string","description":"What the bank says it is"},
  "merchant":{"type":"string","description":"Who was paid or paid, when the service knows"},
  "category":{"type":"string","description":"What the service takes it for, in words"},
  "pending":{"type":"boolean","description":"Not settled: its amount may change and it may go again"},
  "settles":{"type":"string","description":"The id of the pending line this one takes the place of"}},"required":["id","account","day","amount","description"]}`

// Contract is bank.accounts@1.
func Contract() connectors.Contract {
	fails := []string{connectors.CodeAuth, connectors.CodeRateLimited, connectors.CodeUnavailable}
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Bank accounts", Description: "Reads a person's own bank accounts through a service they connected to their bank: the accounts with their balances, and what came in and went out since the last time. It only reads: nothing here moves money or gives an account's number.", Tags: []string{"bank", "money", "budget"}},
		Operations: []connectors.Operation{
			{
				ID: "accounts.list", Title: "List accounts", Description: "The accounts the person let the service read, with their kind, last digits and balances. An auth error means that the bank wants them to sign in again.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result: obj(`"bank":{"type":"string","description":"The bank's name"},
  "accounts":{"type":"array","description":"The accounts","items":`+AccountSchema+`},
  "notes":{"type":"array","description":"What the service says the person should know or do, while everything else is still read: plain sentences to show them","items":{"type":"string"}}`, "bank", "accounts"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"bank":"First Test Bank","accounts":[{"id":"a1","name":"Everyday","kind":"checking","digits":"4821","currency":"USD","balance":"1250.40","at":"2027-01-04T09:00:00Z"}]}`)}},
				Errors:   fails,
			},
			{
				ID: "transactions.sync", Title: "Read what is new", Description: "What is new, changed and gone since the cursor of the last read; without one, everything the service has. Keep the cursor it gives and ask again while more is true. A cursor the service no longer knows is an invalid error: begin again without one, which gives the same lines under the same ids.",
				Effect: connectors.EffectRead,
				Args:   obj(`"cursor":{"type":"string","description":"The last read's cursor; empty for the first"}`),
				Result: obj(`"added":{"type":"array","description":"New lines","items":`+LineSchema+`},
  "changed":{"type":"array","description":"Lines that changed, whole","items":`+LineSchema+`},
  "removed":{"type":"array","description":"The ids of lines that are gone, such as a pending payment that was dropped or settled","items":{"type":"string"}},
  "cursor":{"type":"string","description":"What to ask with next"},
  "more":{"type":"boolean","description":"Whether there is another page now"},
  "preparing":{"type":"boolean","description":"Whether the service is still fetching what came before, so that asking again soon gives more"}`, "added", "changed", "removed", "cursor", "more", "preparing"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"cursor":"c1"}`), Result: json.RawMessage(`{"added":[{"id":"t2","account":"a1","day":"2027-01-04","amount":"-42.10","currency":"USD","description":"CORNER GROCERY 114","merchant":"Corner Grocery","category":"Food and drink"}],"changed":[],"removed":["t1"],"cursor":"c2","more":false,"preparing":false}`)}},
				Errors:   append([]string{connectors.CodeInvalid}, fails...),
			},
			{
				ID: "check", Title: "Check", Description: "Whether the bank still lets the service read.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result:   obj(`"ok":{"type":"boolean","description":"Always true: a failure is an error"}`, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
		},
	}
}

// Contribute registers bank.accounts@1.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, "bank", []connectors.Contract{Contract()}, nil)
}
