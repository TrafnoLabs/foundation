package impl

import (
	"context"
	"net/http"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm/clause"
)

// hasSeats tells whether only its named users may use what an app is for.
func (s *service) hasSeats(app string) bool {
	return slices.Contains(authz.SeatApps(s.deps().Registry), app)
}

// hasNamed tells whether an app or bundle holds an app that has seats.
func (s *service) hasNamed(app string) bool {
	within := catalog.Within(s.deps().Registry, app)
	return slices.ContainsFunc(authz.SeatApps(s.deps().Registry), func(id string) bool { return within[id] })
}

// named are the people named in the tenant for the app who are its members
// still, the first named first.
func (s *service) named(ctx context.Context, rows []catalog.Seat) ([]uint64, error) {
	member := s.deps().Member
	out := []uint64{}
	for _, r := range rows {
		if member != nil {
			if ok, err := member(ctx, r.TenantID, r.UserID); err != nil {
				return nil, err
			} else if !ok {
				continue
			}
		}
		out = append(out, r.UserID)
	}
	return out, nil
}

// seats are the people named for the app in the tenant.
func (s *service) seats(ctx context.Context, o offers, tenant uint64, app string) (appcatalogservice.Seats, error) {
	out := appcatalogservice.Seats{Limit: o.people(app, tenant), Users: []appcatalogservice.SeatUser{}}
	var rows []catalog.Seat
	if err := s.db.WithContext(ctx).Where("app_id = ? AND tenant_id = ?", app, tenant).Order("id").Find(&rows).Error; err != nil {
		return out, err
	}
	users, err := s.named(ctx, rows)
	for i, u := range users {
		out.Users = append(out.Users, appcatalogservice.SeatUser{UserID: u, Covered: out.Limit == 0 || i < out.Limit})
	}
	return out, err
}

// seatsOfAll are the people who have a seat, in every tenant.
func (s *service) seatsOfAll(ctx context.Context, o offers) ([]appcatalogservice.SeatsOf, error) {
	var rows []catalog.Seat
	if err := s.db.WithContext(ctx).Order("tenant_id, app_id, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	var out []appcatalogservice.SeatsOf
	for len(rows) > 0 {
		first := rows[0]
		n := slices.IndexFunc(rows, func(r catalog.Seat) bool { return r.TenantID != first.TenantID || r.AppID != first.AppID })
		if n < 0 {
			n = len(rows)
		}
		users, err := s.named(ctx, rows[:n])
		if err != nil {
			return nil, err
		}
		if limit := o.people(first.AppID, first.TenantID); limit > 0 && len(users) > limit {
			users = users[:limit]
		}
		out = append(out, appcatalogservice.SeatsOf{TenantID: first.TenantID, App: first.AppID, Users: users})
		rows = rows[n:]
	}
	return out, nil
}

// SetSeat names a member as a user of an application, or no longer.
func (s *service) SetSeat(args appcatalogservice.SetSeatArgs) appcatalogservice.SetSeatResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.SetSeatResponse {
		return appcatalogservice.SetSeatResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "app.install", tenantResource(args.TenantID)); f != nil {
		return refuse(f)
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	p, f := s.pkg(args.ServiceArgs, args.App)
	if f != nil {
		return refuse(f)
	}
	if !s.hasSeats(args.App) {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_seats", "everyone may use %s: nobody is named for it", p.Title))
	}
	ctx := args.Context()
	defer s.lock(args.TenantID)()
	kind := "seatTaken"
	if args.Given {
		kind = "seatGiven"
		if member := s.deps().Member; member != nil {
			ok, err := member(ctx, args.TenantID, args.UserID)
			if err != nil {
				return refuse(internal(args.ServiceArgs, err))
			}
			if !ok {
				return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "not_a_member", "that person is not a member of the tenant"))
			}
		}
		o, err := s.offers(ctx)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		now, err := s.seats(ctx, o, args.TenantID, args.App)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		if slices.ContainsFunc(now.Users, func(u appcatalogservice.SeatUser) bool { return u.UserID == args.UserID }) {
			return appcatalogservice.SetSeatResponse{Common: features.OK()}
		}
		if now.Limit > 0 && len(now.Users) >= now.Limit {
			return refuse(fail(args.ServiceArgs, http.StatusConflict, "no_seat_left", "the subscription includes %d of these users: add one to it, or take somebody off the list first", now.Limit))
		}
		if err := s.giveSeat(args.ServiceArgs, args.TenantID, args.App, args.UserID); err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
	} else if err := s.db.WithContext(ctx).Where("app_id = ? AND tenant_id = ? AND user_id = ?", args.App, args.TenantID, args.UserID).Delete(&catalog.Seat{}).Error; err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	if pol := s.deps().Policy; pol != nil {
		pol.Audit(ctx, authz.AccessAudit{Kind: kind, ActorID: args.Principal.UserID, UserID: args.UserID, TenantID: args.TenantID, Action: args.App, Resource: tenantResource(args.TenantID) + "/app:" + args.App})
	}
	s.changed()
	return appcatalogservice.SetSeatResponse{Common: features.OK()}
}

// giveSeat names the person now; one named before, and gone since, comes
// after those there are.
func (s *service) giveSeat(args features.ServiceArgs, tenant uint64, app string, user uint64) error {
	gdb := s.db.WithContext(args.Context())
	if err := gdb.Where("app_id = ? AND tenant_id = ? AND user_id = ?", app, tenant, user).Delete(&catalog.Seat{}).Error; err != nil {
		return err
	}
	return s.db.WithContext(args.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&catalog.Seat{AppID: app, TenantID: tenant, UserID: user, GivenBy: args.Principal.UserID}).Error
}

// firstSeat names whoever installs an application that has named users, a
// member of the tenant, while it has none. A failure only leaves it to be
// done by hand.
func (s *service) firstSeat(args features.ServiceArgs, tenant uint64, app string) {
	member := s.deps().Member
	if !s.hasSeats(app) || member == nil || args.Principal.Kind != features.PrincipalUser {
		return
	}
	ctx := args.Context()
	err := func() error {
		if ok, err := member(ctx, tenant, args.Principal.UserID); err != nil || !ok {
			return err
		}
		now, err := s.seats(ctx, offers{}, tenant, app)
		if err != nil || len(now.Users) > 0 {
			return err
		}
		return s.giveSeat(args, tenant, app, args.Principal.UserID)
	}()
	if err != nil {
		log.Error(ctx, err, "cannot name whoever installed %s as its first user", app)
	}
}
