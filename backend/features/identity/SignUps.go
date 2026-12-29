package identity

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// The states of a sign-up (forge 88k-2).
const (
	SignUpAsked   = "asked"   // a code was sent to the address
	SignUpProved  = "proved"  // the address is theirs
	SignUpCard    = "card"    // Stripe's form is open for their card (forge 88k-3)
	SignUpPaid    = "paid"    // the card was given: the workspace is being made
	SignUpDone    = "done"    // the workspace is theirs
	SignUpUndo    = "undoing" // it did not work out: what was begun is being taken back
	SignUpRefused = "refused" // taken back, for a reason of the person's (Why)
	SignUpUndone  = "undone"  // taken back, for a fault of ours
)

// SignUp is somebody signing up on the public page (forge 88k-2,
// features/signup), from the moment they give an address. One that never
// comes to a workspace is deleted after a week.
type SignUp struct {
	db.Model
	Email string `gorm:"index;not null"` // lower case, as it was given
	// EmailKey is the mailbox behind the address, so that one person has
	// one trial (signup.Mailbox).
	EmailKey  string `gorm:"index;not null"`
	Name      string `gorm:"not null;default:''"`
	Workspace string `gorm:"not null;default:''"`
	// App is the bundle, empty for a person's plan alone; Item and PlanItem
	// are the Billing items charged for, either possibly empty.
	App      string `gorm:"not null;default:''"`
	Item     string `gorm:"not null;default:''"`
	PlanItem string `gorm:"not null;default:''"`
	Trial    bool   `gorm:"not null;default:false"`
	Campaign string `gorm:"not null;default:''"` // from the website's link
	// Source and Medium are where the link was, as its utm tags say.
	Source string `gorm:"not null;default:''"`
	Medium string `gorm:"not null;default:''"`
	Offer  string `gorm:"not null;default:''"` // the offered place it began from
	// Heard is how they heard of Axiom, as they typed it, and News that they
	// ticked the box for news, which is no part of signing up.
	Heard string `gorm:"not null;default:''"`
	News  bool   `gorm:"not null;default:false"`
	// Told is the State the seller's Go to market app was last told of.
	Told     string `gorm:"not null;default:''"`
	State    string `gorm:"index;not null"`
	ProvedAt *time.Time
	TenantID uint64 `gorm:"index;not null;default:0"` // the workspace made of it
	// LiftedAt is when a trial's limits ended for good, at its first payment
	// (forge 88k-5b).
	LiftedAt *time.Time
	// The end of a trial (forge 88k-4a). RemindedFor is the end its owners
	// were written to about, EndedAt when it ended unpaid and what was left
	// of its AI was taken back, and Reason (gtmsignups.Reasons) and
	// ReasonText why it was canceled, when they said.
	RemindedFor *time.Time
	EndedAt     *time.Time
	Reason      string `gorm:"not null;default:''"`
	ReasonText  string `gorm:"not null;default:''"`
	// RemoveOn is the day its payers were told that the workspace of a trial
	// that ended unpaid is deleted, and Warned how many of the two warnings
	// went out (forge 88k-4b).
	RemoveOn *time.Time
	Warned   int `gorm:"not null;default:0"`

	// The payment (forge 88k-3). Seller is the tenant whose Billing charges,
	// Connection its Stripe, Customer its CRM company, and Price and
	// PlanPrice Stripe's prices of Item and PlanItem.
	Seller     uint64 `gorm:"not null;default:0"`
	Connection string `gorm:"not null;default:''"`
	Customer   string `gorm:"not null;default:''"`
	Price      string `gorm:"not null;default:''"`
	PlanPrice  string `gorm:"not null;default:''"`
	Preset     string `gorm:"not null;default:''"`
	// Agreed is what they ticked to be charged by themselves from then on,
	// word for word, with when and from where. It is kept for as long as the
	// subscription and three years more.
	Agreed      string `gorm:"not null;default:''"`
	AgreedAt    *time.Time
	AgreedFrom  string `gorm:"not null;default:''"`
	Charges     string `gorm:"not null;default:''"` // the prices, in words
	TrialDays   int    `gorm:"not null;default:0"`
	FirstCharge *time.Time
	// Try counts the times Stripe's form was opened; Session is the last,
	// open until SessionUntil, on Stripe's own page when Elsewhere.
	Try          int    `gorm:"not null;default:0"`
	Session      string `gorm:"not null;default:''"`
	SessionUntil *time.Time
	Elsewhere    bool `gorm:"not null;default:false"`
	PaidAt       *time.Time
	// Subscription and PlanSubscription are Stripe's.
	Subscription     string `gorm:"index;not null;default:''"`
	PlanSubscription string `gorm:"not null;default:''"`
	InvitationID     uint64 `gorm:"not null;default:0"`
	DoneAt           *time.Time
	Why              string `gorm:"not null;default:''"` // it is taken back
	// The work: who does it now and until when, and when it is due.
	Problem    string `gorm:"not null;default:''"`
	Attempts   int    `gorm:"not null;default:0"`
	NextAt     *time.Time
	Worker     string `gorm:"not null;default:''"`
	LeaseUntil *time.Time
}

// SignUpClaim is a card or a mailbox that has had its free trial, as a keyed
// hash that tells nothing of either (forge 88k-3), for 24 months (signup.KeepClaims).
type SignUpClaim struct {
	db.Model
	Key      string `gorm:"uniqueIndex;not null"`
	SignUpID uint64 `gorm:"index;not null"`
}
