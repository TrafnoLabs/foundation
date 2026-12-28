package budgetnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/budget"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The nodes that keep what a bank gave (forge 83b-1).
const (
	BankAskedID = "budget.bankAsked"
	BankPageID  = "budget.bankPage"
)

func contributeBank(reg *extensions.Registry) {
	in := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	page := in("page", "Page", "What bank.accounts' transactions.sync gave: {added, changed, removed}")
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BankAskedID, Source: source, Order: 492}, Title: "Lines a bank page names", Category: "Data",
		Description: "The bank's ids of every line a page of bank.accounts' transactions.sync names, those it settles or removes among them: the lines to read before Fold bank page works out what changes. Reads and writes nothing.",
		Example:     "Lines a bank page names, then Query budgetTransaction where outsideId is in them",
		Tags:        []string{"budget", "bank", "money"},
		Sample:      cognition.Values{"ids": []any{}},
		Pins:        cognition.Pins{In: []cognition.Pin{page}, Out: []cognition.Pin{cognition.DataPin("ids", "Bank's ids", "json", "The ids, each once")}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var p bank.Page
			if err := decode(in["page"], &p); err != nil {
				return nil, "", fmt.Errorf("page: %w", err)
			}
			ids := []any{}
			for _, id := range budget.Asked(p) {
				ids = append(ids, id)
			}
			return cognition.Values{"ids": ids}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BankPageID, Source: source, Order: 493}, Title: "Fold bank page", Category: "Data",
		Description: "Works out what a page of a connected bank's accounts and lines changes in a budget: the records to make, change and delete, as Write records takes them. A line that settles a pending one takes its record over, a pending one that was dropped is deleted, and what is kept already as it is changes nothing, so a page read twice, or everything read again from the beginning, makes nothing a second time. What is wrong with what the bank gave is a problem in words, which names nothing of it. Reads and writes nothing.",
		Example:     "Fold bank page of what Call connector gave, over the lines Query found, then Write records",
		Tags:        []string{"budget", "bank", "money", "transactions"},
		Sample:      cognition.Values{"accounts": []any{}, "lines": []any{}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "bank", Name: "Bank", Type: "string", Description: "The connected bank's record id, which the records' ids begin with"},
				page,
				in("accounts", "Accounts", "What accounts.list gave, when it was asked"),
				in("keptAccounts", "Accounts kept", "The budgetAccount records of the bank"),
				in("keptLines", "Lines kept", "The budgetTransaction records of the bank whose outsideId the page names"),
			},
			Out: []cognition.Pin{
				cognition.DataPin("accounts", "Account writes", "json", "[{id, values} | {id, set}]"),
				cognition.DataPin("lines", "Line writes", "json", "[{id, values} | {id, set} | {id, delete: true}]"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with what the bank gave; empty when nothing is"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var (
				p     bank.Page
				given []bank.Account
				had   []budget.KeptAccount
				lines []budget.KeptLine
			)
			for _, read := range []struct {
				pin  string
				into any
			}{{"page", &p}, {"accounts", &given}, {"keptAccounts", &had}, {"keptLines", &lines}} {
				if err := decode(in[read.pin], read.into); err != nil {
					return cognition.Values{"accounts": []any{}, "lines": []any{}, "problem": "the bank's answer is not what it should be"}, "", nil
				}
			}
			id, _ := cognition.Get[string](in, "bank")
			var skipped []string
			for _, a := range had {
				if a.Skipped {
					skipped = append(skipped, a.ID)
				}
			}
			as, err := budget.FoldAccounts(id, given, had)
			var ls []budget.Write
			if err == nil {
				ls, err = budget.FoldLines(id, p, lines, skipped)
			}
			if err != nil {
				return cognition.Values{"accounts": []any{}, "lines": []any{}, "problem": err.Error()}, "", nil
			}
			out, err := plain(map[string]any{"accounts": orEmpty(as), "lines": orEmpty(ls)})
			if err != nil {
				return nil, "", err
			}
			out["problem"] = ""
			return out, "", nil
		},
	})
}

func orEmpty(ws []budget.Write) []budget.Write {
	if ws == nil {
		return []budget.Write{}
	}
	return ws
}
