package impl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// reason is why, on one line.
func reason(args features.ServiceArgs, why string, needed bool) (string, *features.ServiceResponse) {
	why = strings.Join(strings.Fields(why), " ")
	if needed && why == "" {
		return "", invalid(args, errors.New("say why: it is kept, and the tenant's Owners read it"))
	}
	if len([]rune(why)) > maxNote {
		return "", invalid(args, fmt.Errorf("say why in at most %d characters", maxNote))
	}
	return why, nil
}

// Suspend closes a tenant and leaves all in it as it is (forge 88k-5): what
// runs in it stops in every process within seconds (features/tenancy), and
// sessions there are refused, not revoked.
func (s *service) Suspend(args tenantservice.SuspendArgs) tenantservice.SuspendResponse {
	fail := func(f *features.ServiceResponse) tenantservice.SuspendResponse {
		return tenantservice.SuspendResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "tenant.suspend", 0); f != nil {
		return fail(f)
	}
	why, f := reason(args.ServiceArgs, args.Why, true)
	if f != nil {
		return fail(f)
	}
	cannot := func(text string) tenantservice.SuspendResponse {
		return fail(args.Fail(http.StatusConflict, log.Code("cannot_suspend").Public(text).New("this tenant cannot be suspended")))
	}
	switch args.TenantID {
	case features.LocalTenantID, features.RootTenantID, features.GlobalTenantID:
		return cannot("This tenant is the server's own and cannot be suspended")
	case args.Principal.TenantID:
		return cannot("You are working in this tenant. Switch to another one first, then suspend it.")
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	if sells, _, err := catalog.Unsettled(s.db.WithContext(args.Context()), t.ID); err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	} else if sells {
		return cannot("This tenant sells the server's applications, so it cannot be suspended")
	}
	row := identity.Suspension{TenantID: t.ID, Why: why, By: args.Principal.UserID, At: time.Now().UTC()}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		if _, err := identity.LockTenant(tx, t.ID); err != nil {
			return err
		}
		if off, err := identity.IsSuspended(tx, t.ID); err != nil || off {
			return errors.Join(err, errSuspended)
		}
		return tx.Create(&row).Error
	})
	if errors.Is(err, errSuspended) {
		return cannot("This tenant is suspended already")
	}
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.changed(args.Context())
	log.With("tenantId", t.ID).Warn(args.Context(), "tenant suspended")
	s.tellOwners(args.Context(), t, "is suspended",
		"was suspended by whoever runs this Axiom. Until it is opened again nobody can sign in to it, its public pages are not available, and its mail and automatic work wait. Nothing in it was deleted.\n\nThe reason they gave: "+why+
			"\n\nA subscription goes on being charged until it is canceled. If you think this is a mistake, or want to cancel, answer this email.")
	return tenantservice.SuspendResponse{Common: features.OK()}
}

var errSuspended = errors.New("the tenant is suspended")

// Lift opens a suspended tenant again. What was due while it was closed is
// not made up for (tenancy.OpenSince).
func (s *service) Lift(args tenantservice.LiftArgs) tenantservice.LiftResponse {
	fail := func(f *features.ServiceResponse) tenantservice.LiftResponse {
		return tenantservice.LiftResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "tenant.suspend", 0); f != nil {
		return fail(f)
	}
	why, f := reason(args.ServiceArgs, args.Why, false)
	if f != nil {
		return fail(f)
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	res := s.db.WithContext(args.Context()).Model(&identity.Suspension{}).Where("tenant_id = ? AND lifted_at IS NULL", t.ID).
		Updates(map[string]any{"lifted_at": time.Now().UTC(), "lifted_by": args.Principal.UserID, "lifted_why": why})
	if res.Error != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(res.Error)))
	}
	if res.RowsAffected == 0 {
		return fail(args.Fail(http.StatusConflict, log.Code("not_suspended").Public("This tenant is not suspended").New("the tenant is not suspended")))
	}
	s.changed(args.Context())
	log.With("tenantId", t.ID).Info(args.Context(), "suspended tenant lifted")
	s.tellOwners(args.Context(), t, "is open again", "is open again, with everything in it as it was. Sign in as before. What it would have done by itself in the meantime was not done.")
	return tenantservice.LiftResponse{Common: features.OK()}
}

// tellOwners writes to a tenant's Owners, without waiting: of a person's own
// one only to their private address (forge 79a-3), since the account's may be
// a business's.
func (s *service) tellOwners(ctx context.Context, t identity.Tenant, subject, body string) {
	if t.Personal() {
		s.private().TellPrivately(ctx, []uint64{t.PersonalOf}, "Your personal tenant "+subject, "Your personal tenant "+t.Name+" "+body)
		return
	}
	s.private().TellAccounts(ctx, authz.Owners(t.ID), t.Name+" "+subject, t.Name+", your workspace in Axiom, "+body)
}

// suspensions reads those of every tenant, the last first.
func (s *service) suspensions(ctx context.Context) (map[uint64][]tenantservice.Suspension, error) {
	var rows []identity.Suspension
	if err := s.db.WithContext(ctx).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	var who []uint64
	for _, r := range rows {
		who = append(who, r.By, r.LiftedBy)
	}
	slices.Sort(who)
	names := map[uint64]string{}
	for _, id := range slices.Compact(who) {
		names[id] = identity.UserName(ctx, s.db, id)
	}
	out := map[uint64][]tenantservice.Suspension{}
	for _, r := range rows {
		out[r.TenantID] = append(out[r.TenantID], tenantservice.Suspension{Suspension: r, ByName: names[r.By], LiftedByName: names[r.LiftedBy]})
	}
	return out, nil
}
