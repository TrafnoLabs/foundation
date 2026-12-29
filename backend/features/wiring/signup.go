package wiring

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/enrichment/enrichtest"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/gin-gonic/gin"
)

var places = &keywatch.Watch{} // one per process

// The trial waiting list's records, of the Waiting lists app the server's
// owner may import (forge 88k-1); without it nobody waits.
const trialList = "wlTrial"

// Signing up (forge 88k-2): the public pages at /start, and the places in
// the free trial.
func init() {
	Register(Feature{
		Name: "signup",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			signup.Contribute(reg, env.SignUp)
			removal.People.Register(reg, removal.PersonPart{Descriptor: extensions.Descriptor{ID: "trials", Order: 250, Source: "signup"}, Title: "Their place in the free trial",
				Remove: func(ctx context.Context, p removal.Person) error { return env.SignUp().Places.Forget(ctx, p.Email) },
				Left: func(ctx context.Context, p removal.Person) ([]string, error) {
					if there, err := env.SignUp().Places.Knows(ctx, p.Email); err != nil || !there {
						return nil, err
					}
					return []string{"places"}, nil
				}})
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil {
				return nil
			}
			if err := env.limitTrials(ctx); err != nil {
				return err
			}
			// What a browser did not wait for is finished here, in whichever
			// process comes first (forge 88k-3)
			go func() {
				tick := time.NewTicker(20 * time.Second)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						if env.Work.Held() {
							continue
						}
						if err := signup.Sweep(ctx, env.SignUp()); err != nil {
							signUpLog.Warn(ctx, "sign-ups under way were not looked at: %v", err)
						}
						if err := signup.Trials(ctx, env.SignUp()); err != nil {
							signUpLog.Warn(ctx, "trials that end soon were not looked at: %v", err)
						}
						if err := signup.Tell(ctx, env.SignUp()); err != nil {
							signUpLog.Warn(ctx, "Go to market was not told of a sign-up: %v", err)
						}
					}
				}
			}()
			go func() {
				tick := time.NewTicker(time.Hour)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						if env.Work.Held() {
							continue
						}
						if err := signup.Purge(ctx, env.SignUp()); err != nil {
							signUpLog.Warn(ctx, "sign-ups that came to nothing were not deleted: %v", err)
						}
						if err := signup.Removals(ctx, env.SignUp()); err != nil {
							signUpLog.Warn(ctx, "trials that are long over were not looked at: %v", err)
						}
					}
				}
			}()
			return nil
		},
		Routes: func(router gin.IRouter, env *Env) {
			if env != nil && env.Identity != nil {
				signup.Register(router, env.SignUp)
			}
		},
	})
}

var signUpLog = logging.In("signup")

// SignUp is what signing up needs.
func (e *Env) SignUp() signup.Deps {
	g := guestDeps(e)
	return signup.Deps{DB: e.Identity.DB, Guest: g, Places: signup.Places{JetStream: g.JetStream, Watch: places}, MX: enrichtest.Resolver(net.DefaultResolver),
		Settings: func(ctx context.Context) signup.Settings {
			st, err := config.Read[signup.Settings](e.Config, deploymentArgs(ctx), signup.SectionID)
			if err != nil {
				signUpLog.Error(ctx, err, "cannot read the sign-up settings: the page stays closed")
				return signup.Settings{}
			}
			return st
		},
		Offers: func(ctx context.Context) (appcatalogservice.SignUpOffersResponse, error) {
			resp := AppCatalog().SignUpOffers(appcatalogservice.SignUpOffersArgs{ServiceArgs: deploymentArgs(ctx)})
			if resp.Common.Code >= 300 {
				return resp, signUpLog.Errorf("%s", resp.Common.Message)
			}
			return resp, nil
		},
		Waiting: func(ctx context.Context) (int, error) {
			l, err := e.onTrialList(ctx, "status", "waiting")
			return len(l), err
		},
		Listed:    func(ctx context.Context, email, status string) { e.markListed(ctx, email, status) },
		Tell:      e.tellSignUp,
		PlanAlone: true,
		Person:    func(ctx context.Context, u uint64) string { return identity.UserName(ctx, e.Identity.DB, u) },
		Base:      func() string { return strings.TrimRight(e.Connections().PublicBase, "/") },
		Shop:      e.signUpShop(),
	}
}

// tellSignUp has the seller's Go to market app keep how far somebody came,
// as the app, once for each step (forge 88k-7). Who waited on the trial list
// is told with their place there, and with the campaign they came to it from.
func (e *Env) tellSignUp(ctx context.Context, t signup.Told) error {
	d := e.RecordDeps()
	if _, ok := installs.Running(ctx, d.Projections, t.Seller, "gtm"); !ok {
		return nil // nobody keeps count there
	}
	listed, err := e.onTrialList(ctx, "email", t.Email)
	if err != nil {
		return err
	}
	if len(listed) > 0 {
		var from string
		_ = json.Unmarshal(listed[0]["_id"], &t.Waitlist)
		if _ = json.Unmarshal(listed[0]["source"], &from); t.Code == "" && from != "beta" {
			t.Code = from
		}
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.AppPrincipal(t.Seller, "gtm")}
	res := d.Bus.Execute(bus.Request{ServiceArgs: args, ID: "signup-told-" + t.ID + "-" + t.Step, Type: "gtm.signup.record", Target: t.ID, Args: raw})
	switch {
	case res.Common.Code < 300:
	case res.Common.ErrorCode == "unknown_command":
		return signUpLog.Errorf("Go to market there is an earlier version: press Update on it")
	case res.Common.Code >= 500 || res.Common.ErrorCode == "conflict":
		return signUpLog.Errorf("%s", res.Common.Message)
	case !strings.Contains(res.Common.Message, "unchanged"): // it would be refused again
		signUpLog.Warn(ctx, "Go to market does not keep a sign-up: %s", res.Common.Message)
	}
	return nil
}

// trialListArgs are the service principal's of the tenant whose form the
// trial list is, by the form's address in the settings.
func (e *Env) trialListArgs(ctx context.Context) (foundation.ServiceArgs, bool) {
	st, _ := config.Read[signup.Settings](e.Config, deploymentArgs(ctx), signup.SectionID)
	u, err := url.Parse(st.List)
	if err != nil {
		return foundation.ServiceArgs{}, false
	}
	_, token, _ := strings.Cut(u.Path, "/f/")
	tenant, ok := forms.TenantOfToken(strings.Trim(token, "/"))
	return foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, ok
}

// onTrialList are those on the trial list with a field's value, at most a
// few: whether anybody waits is what is asked. An address is found however
// its letters were typed.
func (e *Env) onTrialList(ctx context.Context, field, value string) ([]data.Record, error) {
	args, ok := e.trialListArgs(ctx)
	if !ok {
		return nil, nil
	}
	types, err := data.PublishedTypes(ctx, e.RecordDeps(), args.Principal.TenantID)
	if err != nil || !slices.ContainsFunc(types, func(t records.EntityType) bool { return t.ID == trialList }) {
		return nil, err
	}
	raw, _ := json.Marshal(value)
	op := "eq"
	if field == "email" {
		op = "prefix"
	}
	res, err := data.Find(args, e.RecordDeps(), data.Query{Entity: trialList, Filter: &data.Filter{Field: field, Op: op, Value: raw}, Limit: 10})
	return slices.DeleteFunc(res.Records, func(r data.Record) bool {
		var is string
		return json.Unmarshal(r[field], &is) != nil || !strings.EqualFold(strings.TrimSpace(is), value)
	}), err
}

// markListed says on the list what became of somebody.
func (e *Env) markListed(ctx context.Context, email, status string) {
	args, ok := e.trialListArgs(ctx)
	if !ok {
		return
	}
	found, err := e.onTrialList(ctx, "email", email)
	if err != nil {
		signUpLog.Warn(ctx, "the trial list cannot be read: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, r := range found {
		var id, is string
		_ = json.Unmarshal(r["_id"], &id)
		if _ = json.Unmarshal(r["status"], &is); is == status {
			continue
		}
		raw, _ := json.Marshal(map[string]any{"entity": trialList, "set": map[string]any{"status": status, status + "At": now}})
		res := e.RecordDeps().Bus.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("trial-list-%d", foundation.NewTSID()), Type: "record.update", Target: id, Args: raw})
		if res.Common.Code >= 300 {
			signUpLog.Warn(ctx, "the trial list was not told that somebody is %s: %s", status, res.Common.Message)
		}
	}
}
