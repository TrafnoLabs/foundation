package appcatalogservice

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// Paying for the Personal plan (forge 79b-3, documentation/MultiTenant.md ›
// Built in forge 79b-3).

type PersonalPlansArgs struct{ features.ServiceArgs }

// Who pays for the caller in a personal tenant.
const (
	PersonalNobody    = ""          // nobody
	PersonalSelf      = "self"      // they do
	PersonalOther     = "other"     // somebody in the tenant whose offer they took
	PersonalWaits     = "waits"     // they took an offer that is not paid yet
	PersonalElsewhere = "elsewhere" // a business, or their own plan in another tenant
)

// PersonalSubscription is the caller's own in a tenant.
type PersonalSubscription struct {
	Until    time.Time // paid until, zero when not known
	Ends     bool      // it ends then
	Unneeded bool      // because nobody needs it now: it goes on by itself when somebody does
	Unpaid   bool      // the last bill was not paid
	People   int       // how many it is for
	Rate     string    // for one of them
	Interval string    // month or year
}

// PersonalPayer is who offers to pay for everybody.
type PersonalPayer struct {
	UserID uint64
	Name   string
	Pays   bool      // their subscription is paid
	Until  time.Time // when Ends
	Ends   bool
}

// How somebody answered the caller's offer.
const (
	PersonalAnswerYes = "yes"
	PersonalAnswerNo  = "no"
)

// PersonalOnBill is somebody else in the tenant, as who offers to pay for
// them sees them.
type PersonalOnBill struct {
	UserID uint64
	Name   string
	Answer string // PersonalAnswer…, "" until they answer
	Billed bool   // on the bill, or on it once it is paid
}

// PersonalPlan is how it stands in one personal tenant of the caller's.
type PersonalPlan struct {
	TenantID     uint64
	Covered      bool   // somebody in it is paid for, so it has the plan
	By           string // Personal…
	Subscription *PersonalSubscription
	Offers       bool             // the caller offers to pay for everybody
	People       []PersonalOnBill // the others, while the caller offers
	Payer        *PersonalPayer   // somebody else offers
	Answer       string           // the caller's to them
	Pays         int              // how many the caller would pay for now
	Finishing    bool             // paid for, and not all in place yet
	// FreeUntil is until when everything goes on for the caller though nobody
	// pays for them, nil while somebody does; Held is that this is over, and
	// they read and export only. Goes is the day it is deleted (forge 79b-4).
	FreeUntil *time.Time
	Held      bool
	Goes      *time.Time
}

type PersonalPlansResponse struct {
	Common    features.ServiceResponse
	Items     []SaleItem // what it can be paid by, the month first; empty when it is not sold
	Currency  string
	Tenants   []PersonalPlan
	New       bool // the caller may pay for a personal tenant still to be made
	Finishing bool // one paid for is being made
}

type PayPersonalArgs struct {
	features.ServiceArgs
	TenantID uint64 // 0 for one still to be made
	Item     string
}

type PayPersonalResponse struct {
	Common features.ServiceResponse
	URL    string
}

// What SetPersonalBill does.
const (
	PersonalPayAll  = "all"  // offer to pay for everybody
	PersonalPayMine = "mine" // pay for oneself alone again
	PersonalYes     = "yes"  // to an offer
	PersonalNo      = "no"
	PersonalStop    = "stop" // the caller's subscription ends when it is paid until
	PersonalKeep    = "keep" // it does not after all
)

type SetPersonalBillArgs struct {
	features.ServiceArgs
	TenantID uint64
	Do       string
	From     uint64 // whose offer is answered
}

type SetPersonalBillResponse struct{ Common features.ServiceResponse }

type KeepPersonalArgs struct{ features.ServiceArgs }

type KeepPersonalResponse struct{ Common features.ServiceResponse }
