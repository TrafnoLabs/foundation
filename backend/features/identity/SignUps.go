package identity

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// The states of a sign-up (forge 88k-2).
const (
	SignUpAsked  = "asked"  // a code was sent to the address
	SignUpProved = "proved" // the address is theirs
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
	Offer    string `gorm:"not null;default:''"` // the offered place it began from
	State    string `gorm:"index;not null"`
	ProvedAt *time.Time
	TenantID uint64 `gorm:"index;not null;default:0"` // the workspace made of it
}
