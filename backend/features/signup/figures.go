package signup

import (
	"context"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/metrics"
)

// What whoever gives places sees of how signing up goes (forge 88k-5c).

// dayFull is what the alert signupsFull of features/monitoring watches.
var dayFull = metrics.Counter("axiom_signup_full_total", "Visitors who proved their address and were asked to come back tomorrow, because the day's new workspaces were all made.")

// Figures are how signing up goes.
type Figures struct {
	Days    []Day    `json:"days"`    // the last 30 with a new workspace, newest first
	Running int      `json:"running"` // trials now
	Waiting int      `json:"waiting"` // on the trial's waiting list
	Today   int64    `json:"today"`   // of the last 24 hours, which DayCap limits
	DayCap  int      `json:"dayCap"`
	AtCard  []AtCard `json:"atCard"`
}

// Day is one day's new workspaces, by the server's calendar (UTC).
type Day struct {
	Day        string `json:"day"` // 2026-12-29
	Trials     int    `json:"trials"`
	Subscribed int    `json:"subscribed"`
}

// AtCard is somebody who proved their address and gave no card.
type AtCard struct {
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Bundle string    `json:"bundle"`
	At     time.Time `json:"at"`
}

// thinking is how long somebody may look at the price before they count as
// having stopped there.
const thinking = time.Hour

func (d Deps) figures(ctx context.Context, st Settings) (Figures, error) {
	f := Figures{Days: []Day{}, AtCard: []AtCard{}, DayCap: st.TenantsPerDay}
	gdb := d.DB.WithContext(ctx).Model(&identity.SignUp{})
	var made []identity.SignUp
	if err := gdb.Select("id", "trial", "done_at").Where("done_at >= ?", d.now().Truncate(24*time.Hour).AddDate(0, 0, -29)).Order("done_at DESC").Find(&made).Error; err != nil {
		return f, err
	}
	for _, s := range made {
		day := s.DoneAt.UTC().Format(time.DateOnly)
		if n := len(f.Days); n == 0 || f.Days[n-1].Day != day {
			f.Days = append(f.Days, Day{Day: day})
		}
		if at := &f.Days[len(f.Days)-1]; s.Trial {
			at.Trials++
		} else {
			at.Subscribed++
		}
	}
	var stopped []identity.SignUp
	if err := d.DB.WithContext(ctx).Where("tenant_id = 0 AND state IN ? AND proved_at < ?", []string{identity.SignUpProved, identity.SignUpCard}, d.now().Add(-thinking)).Order("proved_at DESC").Limit(50).Find(&stopped).Error; err != nil {
		return f, err
	}
	for _, s := range stopped {
		f.AtCard = append(f.AtCard, AtCard{Email: s.Email, Name: s.Name, Bundle: s.App, At: *s.ProvedAt})
	}
	held, err := d.Places.All(ctx)
	if err != nil {
		return f, err
	}
	for _, p := range held {
		if p.Kind == PlaceRunning {
			f.Running++
		}
	}
	if f.Today, err = d.today(ctx); err != nil {
		return f, err
	}
	if d.Waiting != nil { // the list is an app's, and may be missing
		if f.Waiting, err = d.Waiting(ctx); err != nil {
			log.Warn(ctx, "who waits for a trial cannot be counted: %v", err)
		}
	}
	return f, nil
}
