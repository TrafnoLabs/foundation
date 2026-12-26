package books

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// SplitID is the Split payments node.
const SplitID = "billing.splitPayments"

// Contribute registers the node.
func Contribute(reg *extensions.Registry) {
	records := func(id, name, what string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: what}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SplitID, Source: "billing", Order: 1210}, Title: "Split payments", Category: "Billing",
		Description: "Says which part of each payment and credit note on an invoice is income, in which account, and which is sales tax, at which rate, for reports by the day money came in and for a credit note's own entry. Money fills an invoice's accounts and taxes evenly in the order it was entered, and every share is to the cent: a payment's parts add up to it, and those of an invoice settled in full to what it was sent for. Give all payments and credit notes of each invoice, not only a month's, then keep the parts whose date you want. A payment not entered yet has no _createdAt and counts as the last.",
		Example:     "Query the payments of a month, their invoices and everything paid on those, then Split payments and add up the parts of type income by account",
		Tags:        []string{"billing", "cash basis", "payment", "invoice", "sales tax", "credit note", "report"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				records("invoices", "Invoices", "billingInvoice records"),
				records("payments", "Payments", "Every billingPayment record on them"),
				records("credits", "Credit notes", "Every billingCreditNote record on them"),
			},
			Out: []cognition.Pin{cognition.DataPin("parts", "Parts", "json", "[{id, kind: invoice (what it was sent for), payment or credit, invoice, date (none for an invoice), type: income or tax, account, rate (the tax rate's id, empty for none), percent, amount}]")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			invoices, err := read[[]Invoice](in["invoices"])
			if err != nil {
				return nil, "", fmt.Errorf("invoices: %w", err)
			}
			payments, err := read[[]Money](in["payments"])
			if err != nil {
				return nil, "", fmt.Errorf("payments: %w", err)
			}
			credits, err := read[[]Money](in["credits"])
			if err != nil {
				return nil, "", fmt.Errorf("credits: %w", err)
			}
			parts, err := Split(invoices, payments, credits)
			if err != nil {
				return nil, "", err
			}
			list, err := read[[]any](parts)
			return cognition.Values{"parts": list}, "", err
		},
	})
}
