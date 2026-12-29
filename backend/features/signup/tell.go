package signup

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Told is a sign-up as the seller's Go to market app keeps it (forge 88k-7,
// gtm.signup.record): who signed up, from where, and how far they came. It
// is told again at each step, and what is empty stays as it was there. A
// workspace's name is never told.
type Told struct {
	Seller uint64 `json:"-"`
	ID     string `json:"-"`
	Step   string `json:"-"` // the state it is told for

	Email            string `json:"email"`
	Name             string `json:"name,omitempty"`
	Item             string `json:"item,omitempty"`
	ItemName         string `json:"itemName,omitempty"`
	Plan             string `json:"plan,omitempty"` // month or year
	Source           string `json:"source,omitempty"`
	Medium           string `json:"medium,omitempty"`
	Code             string `json:"code,omitempty"` // the campaign's
	Page             string `json:"page,omitempty"`
	Heard            string `json:"heard,omitempty"`
	News             bool   `json:"news,omitempty"`
	ConfirmedAt      string `json:"confirmedAt,omitempty"`
	CardAt           string `json:"cardAt,omitempty"`
	Waitlist         string `json:"waitlist,omitempty"`
	Subscription     string `json:"subscription,omitempty"`
	PlanSubscription string `json:"planSubscription,omitempty"`
	Company          string `json:"company,omitempty"`
	Reason           string `json:"reason,omitempty"` // why they canceled the trial
	ReasonText       string `json:"reasonText,omitempty"`
}

// telling are the states somebody is told of: from a proved address on.
var telling = []string{identity.SignUpProved, identity.SignUpCard, identity.SignUpPaid, identity.SignUpDone, identity.SignUpRefused, identity.SignUpUndone}

// Tell tells the seller's Go to market app of every sign-up that came a step
// further, in whichever process. One that cannot be told now is told later;
// no sign-up waits for it.
func Tell(ctx context.Context, d Deps) error {
	if d.Tell == nil {
		return nil
	}
	var due []identity.SignUp
	if err := d.DB.WithContext(ctx).Where("state IN ? AND told <> state AND seller <> 0", telling).Order("updated_at").Limit(50).Find(&due).Error; err != nil || len(due) == 0 {
		return err
	}
	sale, err := d.Offers(ctx)
	if err != nil {
		return err
	}
	for _, s := range due {
		if err := d.Tell(ctx, told(s, sale)); err != nil {
			return err // the app cannot take any now
		}
		// updated_at stays: from it is told how long nobody went on
		if err := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ? AND told = ?", s.ID, s.Told).UpdateColumn("told", s.State).Error; err != nil {
			return err
		}
	}
	return nil
}

func told(s identity.SignUp, sale appcatalogservice.SignUpOffersResponse) Told {
	id := strconv.FormatUint(s.ID, 10)
	t := Told{Seller: s.Seller, ID: id, Step: s.State, Email: s.Email, Name: s.Name, Item: s.Item, Source: s.Source, Medium: s.Medium, Code: s.Campaign,
		Page: Path + "/" + s.App, Heard: s.Heard, News: s.News, ConfirmedAt: stamp(s.ProvedAt), CardAt: stamp(s.AgreedAt), Company: s.Customer, Subscription: s.Subscription}
	if t.Reason, t.ReasonText = s.Reason, s.ReasonText; s.Reason != "" { // told again when they say another
		t.Step += "-" + strconv.FormatInt(s.UpdatedAt.UnixMilli(), 10)
	}
	if s.App == PlanOnly {
		t.Item = s.PlanItem
	} else if s.PlanSubscription != askPlan && s.PlanSubscription != noPlan {
		t.PlanSubscription = s.PlanSubscription
	}
	all := slices.Clone(sale.Plans)
	for _, o := range sale.Offers {
		all = append(all, o.Items...)
	}
	if i := slices.IndexFunc(all, func(it appcatalogservice.SaleItem) bool { return it.Item == t.Item }); i >= 0 {
		t.ItemName, t.Plan = all[i].Name, all[i].Interval
	}
	return t
}

func stamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
