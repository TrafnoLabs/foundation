package catalog

import (
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// What is sold (forge 88j-2, documentation/Apps.md › Built in forge 88j-2):
// one tenant, the seller, sells the deployment's applications by
// subscription in its own Billing, and a paid subscription offers its
// application to the customer's tenant. What a person offered (Offer) and
// what was paid for (Entitlement) are kept apart, so neither ever
// overwrites the other.

// SalesID is the one row Seller has.
const SalesID = "sales"

// Seller is the tenant whose Billing sells the applications.
type Seller struct {
	db.Model
	Name     string `gorm:"uniqueIndex;not null"` // SalesID
	TenantID uint64 // 0: nobody sells
	SetBy    uint64
}

// TableName names the table after the feature.
func (Seller) TableName() string { return "app_seller" }

// Sale joins one of a seller's subscription items to the application, most
// often a bundle, it pays for. Its price is the item's, in Billing.
type Sale struct {
	db.Model
	SellerID uint64 `gorm:"uniqueIndex:app_sale;not null"`
	Item     string `gorm:"uniqueIndex:app_sale;not null"`
	AppID    string `gorm:"not null"`
	SetBy    uint64
	// Seats is how many people a subscription to it includes of the
	// applications that have named users; 0 is as many as there are (forge
	// 88j-5).
	Seats int `gorm:"not null;default:0"`
	// Extra is an item that only adds people to another subscription to the
	// same application, one for each it is taken for; it opens nothing.
	Extra bool `gorm:"not null;default:false"`
	// Members is an item whose people are the tenant's own members: each
	// takes one of its Seats (at least 1), or, for one that only adds
	// people, one for each it is taken for (forge 79b-1). Without it Seats
	// says only who may use the applications that have named users. It may
	// open no application.
	Members bool `gorm:"not null;default:false"`
	// Plan is an item that pays for a person's own plan, charged for each
	// person beside what the company buys; it may open no application
	// (forge 88k-2).
	Plan bool `gorm:"not null;default:false"`
	// SignUp puts it on the public sign-up page, Trial lets it be tried
	// there first, and Preset is the kind of tenant an invitation sets up
	// (identity.invitePreset) that its workspace is made as (forge 88k-2).
	SignUp bool   `gorm:"not null;default:false"`
	Trial  bool   `gorm:"not null;default:false"`
	Preset string `gorm:"not null;default:''"`
}

// TableName names the table after the feature.
func (Sale) TableName() string { return "app_sales" }

// Entitlement is one of a seller's subscriptions, as its Billing last had
// it, and the tenant it was joined to. Only the follower of the seller's
// subscription events writes what it says; only a Super Administrator
// joins it to a tenant.
type Entitlement struct {
	db.Model
	SellerID     uint64 `gorm:"uniqueIndex:app_entitlement;not null"`
	Subscription string `gorm:"uniqueIndex:app_entitlement;not null"`
	Customer     string // the CRM company's id
	Item         string
	TenantID     uint64 `gorm:"index"` // 0 until joined
	JoinedBy     uint64
	Status       string     // billingSubscription's
	PaidUntil    *time.Time // the end of the paid period, or of the trial
	Ends         bool       // ends then rather than being paid again
	OpenedAt     *time.Time // when it first paid or began a trial; one that never did gives nothing
	StoppedAt    *time.Time // when it last stopped paying; nil while it pays
	// TrialOver is one canceled in its free trial, so never paid: it stops
	// with no days of grace (forge 88k-4).
	TrialOver bool   `gorm:"not null;default:false"`
	Told      string // the last step of stopping its tenant was told of (Tell…)
	Seq       uint64 // the last event applied
	Quantity  int    `gorm:"not null;default:1"` // how many times it is subscribed to
	// PurchaseID is the purchase that joined it to its tenant, and UserID
	// the person it is for, 0 for everybody there (forge 88k-3).
	PurchaseID uint64 `gorm:"not null;default:0"`
	UserID     uint64 `gorm:"not null;default:0"`
	// NextItem is what it changes to when its paid period ends, "" for
	// nothing (forge 88k-4c). Stripe makes the change; this only tells it.
	NextItem string `gorm:"not null;default:''"`
}

// TableName names the table after the feature.
func (Entitlement) TableName() string { return "app_entitlements" }

// Left is an application a tenant's subscription was for before it changed
// to another (forge 88k-4c): what was made with it can be read and
// exported, until something includes it again.
type Left struct {
	db.Model
	SellerID     uint64 `gorm:"uniqueIndex:app_left_once;not null"`
	TenantID     uint64 `gorm:"uniqueIndex:app_left_once;index;not null"`
	AppID        string `gorm:"uniqueIndex:app_left_once;not null"`
	Subscription string `gorm:"not null"`
	At           time.Time
}

// TableName names the table after the feature.
func (Left) TableName() string { return "app_left" }

// Purchase is something the server is letting somebody pay for, kept before
// they are sent to pay (forge 88k-3): what they may then have bought, and
// for whom. It joins one subscription to one tenant, once, and until then
// that customer's subscriptions to the item are joined to nothing by
// themselves.
type Purchase struct {
	db.Model
	SellerID uint64 `gorm:"uniqueIndex:app_purchase;not null"`
	Key      string `gorm:"uniqueIndex:app_purchase;not null"` // its maker's
	Item     string `gorm:"not null"`
	Quantity int    `gorm:"not null;default:1"`
	TenantID uint64 `gorm:"index;not null;default:0"` // 0: one still to be made
	// Personal is for one person of the tenant, UserID, who may be unknown
	// until the tenant is made; otherwise it is for everybody there.
	Personal  bool   `gorm:"not null;default:false"`
	UserID    uint64 `gorm:"not null;default:0"`
	By        uint64 // who began it, 0 for somebody without an account
	Customer  string `gorm:"index;not null;default:''"` // the CRM company's id
	ExpiresAt time.Time
	// Subscription is the one it joined, at JoinedAt.
	Subscription string `gorm:"index;not null;default:''"`
	JoinedAt     *time.Time
	// Session is Stripe's page where it is paid, on the seller's Connection,
	// for a purchase the catalog itself sees to (forge 79b-3), until
	// SettledAt: joined, given back, or never paid.
	Session    string `gorm:"index;not null;default:''"`
	Connection string `gorm:"not null;default:''"`
	SettledAt  *time.Time
}

// TableName names the table after the feature.
func (Purchase) TableName() string { return "app_purchases" }

// Seat is a person a tenant named for an application that has named users,
// such as App Builder (authz.Action.Seat, forge 88j-5). Where a
// subscription includes fewer people than are named, the ones named first
// have it.
type Seat struct {
	db.Model
	AppID    string `gorm:"uniqueIndex:app_seat;not null"`
	TenantID uint64 `gorm:"uniqueIndex:app_seat;not null"`
	UserID   uint64 `gorm:"uniqueIndex:app_seat;not null"`
	GivenBy  uint64
}

// TableName names the table after the feature.
func (Seat) TableName() string { return "app_seats" }

// Grace is how long an application goes on as before after its
// subscription stops being paid (forge 88j-3).
const Grace = 14 * 24 * time.Hour

// SoonBefore is how long before the end of the grace a tenant is told
// again.
const SoonBefore = 3 * 24 * time.Hour

// How a subscription stands.
const (
	StandingNone    = ""        // it never paid
	StandingPaid    = "paid"    // paid, or in its trial
	StandingGrace   = "grace"   // stopped, and still working for some days
	StandingStopped = "stopped" // its applications can be read and exported only
)

// The steps of stopping a tenant is told of.
const (
	TellGrace = "grace"
	TellSoon  = "soon"
	TellEnded = "ended"
)

// Paying tells whether a subscription's status is one that is paid.
func Paying(status string) bool { return status == "active" || status == "trialing" }

// Standing is how the subscription stands at now, and until when: the end
// of the paid period or of the grace, or when the grace ended.
func (e Entitlement) Standing(now time.Time) (string, time.Time) {
	switch {
	case e.OpenedAt == nil:
		return StandingNone, time.Time{}
	case e.StoppedAt == nil:
		if e.PaidUntil == nil {
			return StandingPaid, time.Time{}
		}
		return StandingPaid, *e.PaidUntil
	}
	if e.TrialOver {
		return StandingStopped, *e.StoppedAt
	}
	until := e.StoppedAt.Add(Grace)
	if now.Before(until) {
		return StandingGrace, until
	}
	return StandingStopped, until
}

// Step is what the subscription's tenant is to be told at now, or "".
func (e Entitlement) Step(now time.Time) string {
	switch s, until := e.Standing(now); {
	case s == StandingStopped:
		return TellEnded
	case s == StandingGrace && !now.Before(until.Add(-SoonBefore)):
		return TellSoon
	case s == StandingGrace:
		return TellGrace
	}
	return ""
}

// Within is the apps and everything they need, themselves included.
func Within(reg *extensions.Registry, ids ...string) map[string]bool {
	by := map[string]Package{}
	for _, p := range Packages.All(reg) {
		by[p.ID] = p
	}
	out := map[string]bool{}
	left := slices.Clone(ids)
	for len(left) > 0 {
		id := left[0]
		left = left[1:]
		if out[id] {
			continue
		}
		out[id] = true
		left = append(left, by[id].Requires...)
	}
	return out
}
