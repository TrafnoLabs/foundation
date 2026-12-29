package impl

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// Personal sides (forge 79a-1). A person is asked, and what was asked is done
// in the transaction that takes their yes, with the tenant's row held
// (identity.LockTenant), so nobody comes in while it changes kind.

// How a question stands.
const (
	stateWaiting = "waiting"
	stateYes     = "yes"
	stateNo      = "no"
)

// person refuses whoever is no person with an account of their own.
func (s *service) person(args features.ServiceArgs) *features.ServiceResponse {
	if f := check(args, "account.personal", 0); f != nil {
		return f
	}
	if args.Principal.Kind != features.PrincipalUser || args.Principal.UserID == 0 || args.Principal.Guest {
		return args.Fail(authz.Status, log.Code("access_denied").Public("Only a person has a personal tenant").New("not a person"))
	}
	var n int64
	if err := s.db.WithContext(args.Context()).Model(&identity.User{}).Where("id = ?", args.Principal.UserID).Count(&n).Error; err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if n == 0 { // single-user mode
		return args.Fail(http.StatusConflict, log.Code("no_account").Public("Set up accounts first").New("there are no accounts"))
	}
	return nil
}

func ownerOf(tenant, user uint64) bool { return slices.Contains(authz.Owners(tenant), user) }

// transact runs fn in a transaction and answers its error.
func (s *service) transact(args features.ServiceArgs, fn func(tx *gorm.DB) error) features.ServiceResponse {
	err := s.db.WithContext(args.Context()).Transaction(fn)
	identity.Changed()
	if err != nil {
		return *identity.FailPersonal(args, err)
	}
	return features.OK()
}

func named(u identity.User) string { return cmp.Or(u.DisplayName, u.Username) }

// members are a tenant's, by name.
func members(tx *gorm.DB, tenant uint64) (out []identity.User, err error) {
	err = tx.Joins("JOIN memberships ON memberships.user_id = users.id").
		Where("memberships.tenant_id = ? AND memberships.kind = ?", tenant, identity.KindMember).Order("users.username").Find(&out).Error
	return out, err
}

// MySides lists the caller's tenants and the questions they are asked.
func (s *service) MySides(args tenantservice.MySidesArgs) tenantservice.MySidesResponse {
	if f := s.person(args.ServiceArgs); f != nil {
		return tenantservice.MySidesResponse{Common: *f}
	}
	broke := func(err error) tenantservice.MySidesResponse {
		return tenantservice.MySidesResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	ctx, me := args.Context(), args.Principal.UserID
	tx := func() *gorm.DB { return s.db.WithContext(ctx) }
	tenants, err := identity.TenantsOf(tx(), me)
	if err != nil {
		return broke(err)
	}
	out := tenantservice.MySidesResponse{Common: features.OK(), Most: identity.MaxPersonalPeople, Off: !identity.PersonalOn(ctx)}
	own := false
	for _, t := range tenants {
		side := tenantservice.MySide{Tenant: t, Owner: ownerOf(t.ID, me)}
		if t.Personal() {
			if side.Helps, err = s.personalHelps(args.ServiceArgs, t.ID); err != nil {
				return broke(err)
			}
		}
		own = own || t.PersonalOf == me
		if side.CannotLeave, err = s.cannotLeave(ctx, t, me, len(tenants)); err != nil {
			return broke(err)
		}
		if !t.Personal() && !side.Owner {
			out.Sides = append(out.Sides, side)
			continue
		}
		if !t.Personal() {
			if side.Problems, err = s.problems(ctx, t, me); err != nil {
				return broke(err)
			}
		}
		people, err := members(tx(), t.ID)
		if err != nil {
			return broke(err)
		}
		if len(people) <= identity.MaxPersonalPeople {
			for _, u := range people {
				side.People = append(side.People, tenantservice.PersonalPerson{UserID: u.ID, Name: named(u), Owner: ownerOf(t.ID, u.ID), Mine: t.PersonalOf == u.ID})
			}
		}
		if side.Owner {
			if side.Questions, err = s.asked(ctx, t.ID); err != nil {
				return broke(err)
			}
		}
		out.Sides = append(out.Sides, side)
	}
	if !own && !out.Off {
		var u identity.User
		if err := tx().First(&u, me).Error; err != nil {
			return broke(err)
		}
		if out.Sponsored, err = identity.Sponsored(tx(), me); err != nil {
			return broke(err)
		}
		out.Offer = out.Sponsored && u.PersonalOfferedAt == nil
		out.MayMake = out.Sponsored || authz.Check(ctx, args.Principal, "tenant.create", "app").Allowed
	}
	if out.Questions, err = s.questions(ctx, me); err != nil {
		return broke(err)
	}
	return out
}

// problems is everything that stops t from becoming user's personal side.
func (s *service) problems(ctx context.Context, t identity.Tenant, user uint64) ([]identity.PersonalProblem, error) {
	out, err := identity.PersonalProblems(s.db.WithContext(ctx), t, user)
	if err != nil {
		return nil, err
	}
	more, err := identity.PersonalBlocked(ctx, t.ID)
	return append(out, more...), err
}

// asked is what a tenant's Owner sees of the questions about it: the last to
// each person, while it waits or its answer stands.
func (s *service) asked(ctx context.Context, tenant uint64) (out []tenantservice.PersonalQuestion, err error) {
	var all []identity.PersonalAsk
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("id DESC").Find(&all).Error; err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, a := range all {
		state := stateOf(a)
		if a.Kind == identity.AskHelp { // asked of the Owner, not by them
			continue
		}
		name := cmp.Or(a.Username, a.Email)
		if state == "" || state == stateYes && a.Kind != identity.AskTurn || seen[a.Kind+name] {
			continue
		}
		seen[a.Kind+name] = true
		if a.Kind != identity.AskJoin { // they are in it, so their name is known
			name = cmp.Or(identity.UserName(ctx, s.db, a.UserID), name)
		}
		out = append(out, tenantservice.PersonalQuestion{ID: a.ID, Kind: a.Kind, Name: name, State: state, Expires: a.ExpiresAt})
	}
	return out, nil
}

// stateOf is how a question stands, "" when it is over.
func stateOf(a identity.PersonalAsk) string {
	now := time.Now()
	switch {
	case a.AnsweredAt == nil && a.ExpiresAt.After(now):
		return stateWaiting
	case a.AnsweredAt == nil:
		return ""
	case a.Yes && a.ExpiresAt.After(now):
		return stateYes
	case !a.Yes && a.AnsweredAt.Add(identity.PersonalNoStands).After(now):
		return stateNo
	}
	return ""
}

// questions are those user is asked.
func (s *service) questions(ctx context.Context, user uint64) (out []tenantservice.MyQuestion, err error) {
	var asks []identity.PersonalAsk
	if err := identity.OpenAsks(s.db.WithContext(ctx)).Where("user_id = ?", user).Order("id").Find(&asks).Error; err != nil {
		return nil, err
	}
	for _, a := range asks {
		q := tenantservice.MyQuestion{ID: a.ID, Kind: a.Kind, TenantID: a.TenantID, Tenant: identity.TenantName(ctx, s.db, a.TenantID), From: identity.UserName(ctx, s.db, a.AskedBy), Expires: a.ExpiresAt, Hours: a.Hours, Note: a.Note}
		if a.Helper != 0 {
			q.Helper = identity.UserName(ctx, s.db, a.Helper)
		}
		people, err := members(s.db.WithContext(ctx), a.TenantID)
		if err != nil {
			return nil, err
		}
		for _, u := range people {
			if u.ID != user {
				q.People = append(q.People, named(u))
			}
		}
		out = append(out, q)
	}
	return out, nil
}

// MakePersonal makes the caller a personal side: a new one, or of a tenant of
// theirs, asking the others in it first.
func (s *service) MakePersonal(args tenantservice.MakePersonalArgs) tenantservice.MakePersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.MakePersonalResponse {
		return tenantservice.MakePersonalResponse{Common: *f}
	}
	if f := s.person(args.ServiceArgs); f != nil {
		return fail(f)
	}
	if !identity.PersonalOn(args.Context()) {
		return fail(identity.FailPersonal(args.ServiceArgs, identity.Refuse("personal_off", "Personal tenants are switched off on this server")))
	}
	if err := identity.NeedsAddress(s.db.WithContext(args.Context()), args.Principal.UserID); err != nil {
		return fail(identity.FailPersonal(args.ServiceArgs, err))
	}
	if args.TenantID == 0 {
		return s.newPersonal(args)
	}
	ctx, me := args.Context(), args.Principal.UserID
	t, f := s.owned(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	if t.Personal() {
		return tenantservice.MakePersonalResponse{Common: features.OK(), Tenant: t}
	}
	blocked, err := identity.PersonalBlocked(ctx, t.ID)
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	out := tenantservice.MakePersonalResponse{}
	out.Common = s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		waiting, err := s.turn(tx, args.TenantID, me, blocked, true)
		out.Waiting = waiting
		return err
	})
	if out.Common.Code >= 300 {
		return tenantservice.MakePersonalResponse{Common: out.Common}
	}
	t, f = s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	out.Tenant = t
	if t.Personal() {
		log.With("tenantId", t.ID).Info(ctx, "a tenant became a personal tenant")
	}
	return out
}

// newPersonal makes a new tenant that is the caller's own, which a business
// that pays for them gives them (forge 79b-2), or the right to make tenants.
func (s *service) newPersonal(args tenantservice.MakePersonalArgs) tenantservice.MakePersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.MakePersonalResponse {
		return tenantservice.MakePersonalResponse{Common: *f}
	}
	sponsored, err := identity.Sponsored(s.db.WithContext(args.Context()), args.Principal.UserID)
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if !sponsored {
		if f := check(args.ServiceArgs, "tenant.create", 0); f != nil {
			return fail(f)
		}
	}
	me, f := s.findUser(args.ServiceArgs, args.Principal.UserID)
	if f != nil {
		return fail(f)
	}
	name, err := identity.Name("name", cmp.Or(strings.TrimSpace(args.Name), identity.PersonalName(me)))
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	t := identity.Tenant{Name: name, Kind: identity.TenantPersonal, PersonalOf: me.ID}
	resp := s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		if err := hasOne(tx, me.ID, 0); err != nil {
			return err
		}
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		if err := identity.Agreed(tx).Create(&identity.Membership{TenantID: t.ID, UserID: me.ID}).Error; err != nil {
			return err
		}
		if err := identity.AnsweredPersonal(tx, me.ID); err != nil {
			return err
		}
		return identity.Grant(args.Context(), tx, authz.GrantArgs{UserID: me.ID, RoleID: identity.CreatorRole, Resource: authz.Resource("tenant", t.ID), By: me.ID})
	})
	if resp.Code >= 300 {
		return tenantservice.MakePersonalResponse{Common: *s.oneEach(args.ServiceArgs, &resp, me.ID, 0)}
	}
	log.With("tenantId", t.ID).Info(args.Context(), "a personal tenant was made")
	return tenantservice.MakePersonalResponse{Common: resp, Tenant: t, Covered: sponsored}
}

// LaterPersonal is the caller's *Not now* to being told that they may have a
// personal tenant. They may make one all the same.
func (s *service) LaterPersonal(args tenantservice.LaterPersonalArgs) tenantservice.LaterPersonalResponse {
	if f := s.person(args.ServiceArgs); f != nil {
		return tenantservice.LaterPersonalResponse{Common: *f}
	}
	if err := identity.AnsweredPersonal(s.db.WithContext(args.Context()), args.Principal.UserID); err != nil {
		return tenantservice.LaterPersonalResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return tenantservice.LaterPersonalResponse{Common: features.OK()}
}

// Sponsor sets whether a tenant's members have what a paid seat includes.
func (s *service) Sponsor(args tenantservice.SponsorArgs) tenantservice.SponsorResponse {
	fail := func(f *features.ServiceResponse) tenantservice.SponsorResponse {
		return tenantservice.SponsorResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "tenant.sponsor", 0); f != nil {
		return fail(f)
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return fail(f)
	}
	if t.Personal() || t.ID == features.GlobalTenantID {
		return fail(identity.FailPersonal(args.ServiceArgs, identity.Refuse("not_a_business", "Only a business's tenant gives its members a personal tenant")))
	}
	if err := s.db.WithContext(args.Context()).Model(&identity.Tenant{}).Where("id = ?", t.ID).Update("sponsors", args.On).Error; err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	log.With("tenantId", t.ID, "on", args.On).Info(args.Context(), "whether a tenant's members have what a paid seat includes changed")
	return tenantservice.SponsorResponse{Common: features.OK()}
}

// hasOne refuses a second personal side to user, tenant itself aside.
func hasOne(tx *gorm.DB, user, tenant uint64) error {
	own, err := identity.PersonalTenant(tx, user)
	if err != nil || own.ID == 0 || own.ID == tenant {
		return err
	}
	return identity.Refuse("has_one", "You have a personal tenant already: %s", own.Name)
}

// oneEach says it in words when two made at once met the unique index.
func (s *service) oneEach(args features.ServiceArgs, resp *features.ServiceResponse, user, tenant uint64) *features.ServiceResponse {
	if resp.Code < 500 {
		return resp
	}
	if err := hasOne(s.db.WithContext(args.Context()), user, tenant); err != nil {
		return identity.FailPersonal(args, err)
	}
	return resp
}

// owned finds a tenant whose Owner the caller is, as somebody in it.
func (s *service) owned(args features.ServiceArgs, id uint64) (identity.Tenant, *features.ServiceResponse) {
	me := args.Principal.UserID
	if !ownerOf(id, me) || !identity.IsMember(args.Context(), s.db, id, me) {
		return identity.Tenant{}, args.Fail(authz.Status, log.Code("not_owner").Public("Only its Owner decides this").New("not the tenant's Owner"))
	}
	return s.find(args, id)
}

// turn makes the tenant owner's personal side once everybody else in it has
// said yes, and gives those who have not. With ask it asks whoever was not
// asked yet, and refuses what cannot be; without, nothing is an error.
func (s *service) turn(tx *gorm.DB, tenant, owner uint64, blocked []identity.PersonalProblem, ask bool) (waiting []string, err error) {
	t, err := identity.LockTenant(tx, tenant)
	if err != nil || t.ID == 0 || t.Personal() {
		return nil, err
	}
	problems, err := identity.PersonalProblems(tx, t, owner)
	if err != nil {
		return nil, err
	}
	if problems = append(problems, blocked...); len(problems) > 0 {
		if !ask {
			return nil, nil
		}
		texts := make([]string, len(problems))
		for i, p := range problems {
			texts[i] = p.Text
		}
		return nil, identity.Refuse("personal_problems", "%s", strings.Join(texts, ". "))
	}
	people, err := members(tx, tenant)
	if err != nil {
		return nil, err
	}
	in := false
	for _, u := range people {
		if u.ID == owner {
			in = true
			continue
		}
		var last []identity.PersonalAsk
		if err := tx.Where("tenant_id = ? AND user_id = ? AND kind = ? AND asked_by = ?", tenant, u.ID, identity.AskTurn, owner).Order("id DESC").Limit(1).Find(&last).Error; err != nil {
			return nil, err
		}
		state := ""
		if len(last) > 0 {
			state = stateOf(last[0])
		}
		switch {
		case state == stateYes:
			continue
		case state == stateNo && ask:
			return nil, identity.Refuse("said_no", "%s said no. You can ask again after %s", named(u), last[0].AnsweredAt.Add(identity.PersonalNoStands).Format("2 January 2006"))
		case state == "" && ask:
			if err := tx.Create(&identity.PersonalAsk{TenantID: tenant, UserID: u.ID, Username: u.Username, Kind: identity.AskTurn, AskedBy: owner, ExpiresAt: time.Now().Add(identity.PersonalAskLifetime).UTC()}).Error; err != nil {
				return nil, err
			}
		}
		waiting = append(waiting, named(u))
	}
	if !in || len(waiting) > 0 {
		return waiting, nil
	}
	return nil, tx.Model(&identity.Tenant{}).Where("id = ?", tenant).Updates(map[string]any{"kind": identity.TenantPersonal, "personal_of": owner}).Error
}

// AskPersonal asks somebody into the caller's personal side.
func (s *service) AskPersonal(args tenantservice.AskPersonalArgs) tenantservice.AskPersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.AskPersonalResponse {
		return tenantservice.AskPersonalResponse{Common: *f}
	}
	if f := s.person(args.ServiceArgs); f != nil {
		return fail(f)
	}
	if strings.TrimSpace(args.Email) != "" {
		return s.askByEmail(args)
	}
	username, err := identity.Username(args.Username)
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	if _, f := s.owned(args.ServiceArgs, args.TenantID); f != nil {
		return fail(f)
	}
	return tenantservice.AskPersonalResponse{Common: s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, args.TenantID)
		if err != nil {
			return err
		}
		if !t.Personal() {
			return identity.Refuse("not_personal", "This is not a personal tenant: add members in Administration › Tenants")
		}
		if t.ClosesAt != nil {
			return errCloses
		}
		var u identity.User
		if err := tx.Where("username = ? AND disabled = ?", username, false).Limit(1).Find(&u).Error; err != nil {
			return err
		}
		people, err := members(tx, t.ID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(people, func(p identity.User) bool { return p.Username == username }) {
			return identity.Refuse("already_member", "%s is in it already", username)
		}
		if err := notAsked(tx.Where("tenant_id = ? AND username = ? AND kind = ?", t.ID, username, identity.AskJoin), username); err != nil {
			return err
		}
		if err := identity.PersonalRoom(tx, t.ID); err != nil {
			return err
		}
		return tx.Create(&identity.PersonalAsk{TenantID: t.ID, UserID: u.ID, Username: username, Kind: identity.AskJoin, AskedBy: args.Principal.UserID, ExpiresAt: time.Now().Add(identity.PersonalAskLifetime).UTC()}).Error
	})}
}

// notAsked refuses to ask who, whose questions asked finds, while one waits
// or a no stands.
func notAsked(asked *gorm.DB, who string) error {
	var last []identity.PersonalAsk
	if err := asked.Order("id DESC").Limit(1).Find(&last).Error; err != nil || len(last) == 0 {
		return err
	}
	switch stateOf(last[0]) {
	case stateWaiting:
		return identity.Refuse("already_asked", "%s has been asked and has not answered", who)
	case stateNo:
		return identity.Refuse("said_no", "%s said no. You can ask again after %s", who, last[0].AnsweredAt.Add(identity.PersonalNoStands).Format("2 January 2006"))
	}
	return nil
}

// askByEmail mails somebody a link into the caller's personal side. The
// answer is the same whether or not the address has an account.
func (s *service) askByEmail(args tenantservice.AskPersonalArgs) tenantservice.AskPersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.AskPersonalResponse {
		return tenantservice.AskPersonalResponse{Common: *f}
	}
	email, err := identity.Email(args.Email)
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	email = strings.ToLower(email)
	if _, f := s.owned(args.ServiceArgs, args.TenantID); f != nil {
		return fail(f)
	}
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	ctx, me := args.Context(), args.Principal.UserID
	ask := identity.PersonalAsk{TenantID: args.TenantID, Email: email, LinkHash: hash, Kind: identity.AskJoin, AskedBy: me}
	resp := s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, args.TenantID)
		if err != nil {
			return err
		}
		if !t.Personal() {
			return identity.Refuse("not_personal", "This is not a personal tenant: add members in Administration › Tenants")
		}
		if t.ClosesAt != nil {
			return errCloses
		}
		if err := notAsked(tx.Where("tenant_id = ? AND email = ? AND kind = ?", t.ID, email, identity.AskJoin), email); err != nil {
			return err
		}
		var day int64
		if err := tx.Model(&identity.PersonalAsk{}).Where("asked_by = ? AND email <> '' AND created_at > ?", me, time.Now().UTC().Add(-24*time.Hour)).Count(&day).Error; err != nil {
			return err
		}
		if day >= identity.PersonalMailsPerDay {
			return identity.Refuse("too_many_mails", "You have asked %d people by email today. Try again tomorrow", day)
		}
		if err := identity.PersonalRoom(tx, t.ID); err != nil {
			return err
		}
		ask.ExpiresAt = time.Now().Add(identity.PersonalAskLifetime).UTC()
		return tx.Create(&ask).Error
	})
	if resp.Code >= 300 {
		return tenantservice.AskPersonalResponse{Common: resp}
	}
	from := identity.UserName(ctx, s.db, me)
	err = s.private().Send(ctx, factors.Letter{To: email, Subject: from + " asks you into their personal tenant on Axiom",
		Body: from + " asks you to come into their personal tenant on Axiom, a private place for at most three people that no business can open.\n\nThe link works once, until " + ask.ExpiresAt.Format("2 January 2006") + ". If you do not know who this is, ignore this email.",
		Path: "/invite#" + identity.PersonalLink + token})
	if err != nil {
		log.With("tenantId", args.TenantID).Error(ctx, err, "somebody asked into a personal tenant was not mailed")
		if err := s.db.WithContext(ctx).Delete(&ask).Error; err != nil {
			return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		return fail(identity.FailPersonal(args.ServiceArgs, identity.Refuse("no_mail", "This server could not send the mail, so nobody was asked. Ask them by their username")))
	}
	return tenantservice.AskPersonalResponse{Common: resp}
}

// HandOver asks somebody in the caller's personal side to take it over.
func (s *service) HandOver(args tenantservice.HandOverArgs) tenantservice.HandOverResponse {
	if f := s.person(args.ServiceArgs); f != nil {
		return tenantservice.HandOverResponse{Common: *f}
	}
	return tenantservice.HandOverResponse{Common: s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, args.TenantID)
		if err != nil {
			return err
		}
		if !t.Personal() || t.PersonalOf != args.Principal.UserID {
			return identity.Refuse("not_yours", "Only the person whose side it is can hand it over")
		}
		people, err := members(tx, t.ID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(people, func(u identity.User) bool { return u.ID == args.UserID })
		if i < 0 || args.UserID == t.PersonalOf {
			return identity.Refuse("not_there", "It can be handed only to somebody else in it")
		}
		var open int64
		if err := identity.OpenAsks(tx).Model(&identity.PersonalAsk{}).Where("tenant_id = ? AND kind = ?", t.ID, identity.AskOwn).Count(&open).Error; err != nil {
			return err
		}
		if open > 0 {
			return identity.Refuse("already_asked", "Somebody has been asked already and has not answered")
		}
		return tx.Create(&identity.PersonalAsk{TenantID: t.ID, UserID: args.UserID, Username: people[i].Username, Kind: identity.AskOwn, AskedBy: args.Principal.UserID, ExpiresAt: time.Now().Add(identity.PersonalAskLifetime).UTC()}).Error
	})}
}

var errNoQuestion = errors.New("there is no such question")

func noQuestion(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusNotFound, log.Code("no_question").Public("This question is over").Wrap(errNoQuestion))
}

// AnswerPersonal takes the caller's answer, and with a yes does what was
// asked, in one commit.
func (s *service) AnswerPersonal(args tenantservice.AnswerPersonalArgs) tenantservice.AnswerPersonalResponse {
	fail := func(f *features.ServiceResponse) tenantservice.AnswerPersonalResponse {
		return tenantservice.AnswerPersonalResponse{Common: *f}
	}
	if f := s.person(args.ServiceArgs); f != nil {
		return fail(f)
	}
	ctx, me := args.Context(), args.Principal.UserID
	var a identity.PersonalAsk
	if err := identity.OpenAsks(s.db.WithContext(ctx)).Where("id = ? AND user_id = ?", args.QuestionID, me).Limit(1).Find(&a).Error; err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if a.ID == 0 {
		return fail(noQuestion(args.ServiceArgs))
	}
	if args.Yes && a.Kind != identity.AskHelp { // they come into a personal side
		if err := identity.NeedsAddress(s.db.WithContext(ctx), me); err != nil {
			return fail(identity.FailPersonal(args.ServiceArgs, err))
		}
	}
	// What other features and the grants say is read outside the transaction
	stands := !args.Yes || ownerOf(a.TenantID, a.AskedBy)
	gone := "Whoever asked is no longer its Owner"
	if args.Yes && a.Kind == identity.AskHelp {
		asker := features.Principal{Kind: features.PrincipalUser, UserID: a.AskedBy, TenantID: features.LocalTenantID}
		stands, gone = authz.Check(ctx, asker, "tenant.help", "app").Allowed, "Whoever asked no longer looks after this server"
	}
	var blocked []identity.PersonalProblem
	if args.Yes && a.Kind == identity.AskTurn {
		var err error
		if blocked, err = identity.PersonalBlocked(ctx, a.TenantID); err != nil {
			return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
	}
	if !stands {
		return fail(identity.FailPersonal(args.ServiceArgs, identity.Refuse("asker_gone", "%s", gone)))
	}
	resp := s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, a.TenantID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		took := identity.OpenAsks(tx).Model(&identity.PersonalAsk{}).Where("id = ?", a.ID).Updates(map[string]any{"answered_at": now, "yes": args.Yes})
		if took.Error != nil {
			return took.Error
		}
		if took.RowsAffected == 0 || t.ID == 0 {
			return errNoQuestion
		}
		if !args.Yes {
			return nil
		}
		switch a.Kind {
		case identity.AskTurn:
			_, err := s.turn(tx, t.ID, a.AskedBy, blocked, false)
			return err
		case identity.AskJoin:
			if !t.Personal() {
				return errNoQuestion
			}
			return identity.JoinTenant(ctx, identity.Agreed(tx), t.ID, me, me)
		case identity.AskHelp:
			if !t.Personal() || t.PersonalOf != me {
				return errNoQuestion
			}
			return startHelp(args.ServiceArgs, tx, a)
		}
		return s.takeOver(args.ServiceArgs, tx, t, a, me)
	})
	if resp.Code == http.StatusInternalServerError {
		var still int64
		if s.db.WithContext(ctx).Model(&identity.PersonalAsk{}).Where("id = ? AND answered_at IS NULL", a.ID).Count(&still).Error == nil && still == 0 {
			return fail(noQuestion(args.ServiceArgs))
		}
		if a.Kind == identity.AskOwn {
			resp = *s.oneEach(args.ServiceArgs, &resp, me, a.TenantID)
		}
	}
	if resp.Code < 300 && args.Yes && a.Kind == identity.AskJoin {
		s.private().TellJoined(ctx, a.TenantID, me)
	}
	return tenantservice.AnswerPersonalResponse{Common: resp}
}

// takeOver makes the side me's own, with the Owner role; whose it was keeps
// theirs and may now leave.
func (s *service) takeOver(args features.ServiceArgs, tx *gorm.DB, t identity.Tenant, a identity.PersonalAsk, me uint64) error {
	if !t.Personal() || t.PersonalOf != a.AskedBy {
		return errNoQuestion
	}
	var in int64
	if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", t.ID, me, identity.KindMember).Count(&in).Error; err != nil {
		return err
	}
	if in == 0 {
		return errNoQuestion
	}
	if err := hasOne(tx, me, t.ID); err != nil {
		return err
	}
	if err := tx.Model(&identity.Tenant{}).Where("id = ?", t.ID).Updates(map[string]any{"personal_of": me, "closes_at": nil}).Error; err != nil {
		return err
	}
	// What waited for whose it was is asked of nobody else
	if err := tx.Where("tenant_id = ? AND kind = ? AND answered_at IS NULL", t.ID, identity.AskHelp).Delete(&identity.PersonalAsk{}).Error; err != nil {
		return err
	}
	return identity.Grant(args.Context(), tx, authz.GrantArgs{UserID: me, RoleID: identity.CreatorRole, Resource: authz.Resource("tenant", t.ID), By: a.AskedBy})
}

// WithdrawPersonal takes back a question the caller asked, as if it had not
// been: also a yes to a tenant's becoming personal that others still wait on.
func (s *service) WithdrawPersonal(args tenantservice.WithdrawPersonalArgs) tenantservice.WithdrawPersonalResponse {
	if f := s.person(args.ServiceArgs); f != nil {
		return tenantservice.WithdrawPersonalResponse{Common: *f}
	}
	mine := func() *gorm.DB {
		return s.db.WithContext(args.Context()).Where("id = ? AND asked_by = ? AND (answered_at IS NULL OR yes = ?)", args.QuestionID, args.Principal.UserID, true)
	}
	// One that was mailed is ended, not forgotten: it counts for the day's limit
	took := mine().Where("email <> '' AND expires_at > ?", time.Now().UTC()).Model(&identity.PersonalAsk{}).Update("expires_at", time.Now().UTC())
	if took.Error == nil && took.RowsAffected == 0 {
		took = mine().Where("email = ''").Delete(&identity.PersonalAsk{})
	}
	if took.Error != nil {
		return tenantservice.WithdrawPersonalResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(took.Error))}
	}
	if took.RowsAffected == 0 {
		return tenantservice.WithdrawPersonalResponse{Common: *noQuestion(args.ServiceArgs)}
	}
	return tenantservice.WithdrawPersonalResponse{Common: features.OK()}
}

// cannotLeave says why user may not leave t, "" when they may.
func (s *service) cannotLeave(ctx context.Context, t identity.Tenant, user uint64, tenants int) (string, error) {
	var owners []uint64
	if pol := authz.Installed(); pol != nil {
		grants, err := pol.HoldersOn(s.db.WithContext(ctx), t.ID)
		if err != nil {
			return "", err
		}
		for _, g := range grants {
			if g.RoleID == authz.RoleOwner && g.UserID != 0 {
				owners = append(owners, g.UserID)
			}
		}
	}
	switch {
	case t.PersonalOf == user:
		return "It is your own: hand it to somebody in it, or close it", nil
	case tenants <= 1:
		return "It is the only tenant your account is in", nil
	case slices.Contains(owners, user) && !slices.ContainsFunc(owners, func(o uint64) bool { return o != user && identity.IsMember(ctx, s.db, t.ID, o) }):
		return "You are its only Owner: make somebody else its Owner first", nil
	}
	return "", nil
}

// Leave takes the caller out of a tenant.
func (s *service) Leave(args tenantservice.LeaveArgs) tenantservice.LeaveResponse {
	fail := func(f *features.ServiceResponse) tenantservice.LeaveResponse {
		return tenantservice.LeaveResponse{Common: *f}
	}
	if f := s.person(args.ServiceArgs); f != nil {
		return fail(f)
	}
	ctx, me := args.Context(), args.Principal.UserID
	if !identity.IsMember(ctx, s.db, args.TenantID, me) {
		return fail(args.Fail(http.StatusNotFound, log.Code("tenant_not_found").New("you are not in this tenant")))
	}
	held, err := authz.GrantsIn(me, args.TenantID)
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	resp := s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, args.TenantID)
		if err != nil {
			return err
		}
		mine, err := identity.TenantsOf(tx, me)
		if err != nil {
			return err
		}
		why, err := s.with(tx).cannotLeave(ctx, t, me, len(mine))
		if err != nil {
			return err
		}
		if why != "" {
			return identity.Refuse("cannot_leave", "%s", why)
		}
		// Nothing asked by them or of them stays open
		if err := tx.Where("tenant_id = ? AND (user_id = ? OR asked_by = ?)", t.ID, me, me).Delete(&identity.PersonalAsk{}).Error; err != nil {
			return err
		}
		if err := s.part(tx, t, me, held); err != nil {
			return err
		}
		return leave(args.ServiceArgs, tx, t.ID, me)
	})
	if resp.Code < 300 {
		s.private().TellLeft(ctx, args.TenantID, me)
	}
	return tenantservice.LeaveResponse{Common: resp}
}

// private tells people things where no business reads them.
func (s *service) private() factors.Keeper { return factors.Keeper{DB: s.db} }

// with is the service reading through tx.
func (s *service) with(tx *gorm.DB) *service { return &service{db: tx, maxGuests: s.maxGuests} }
