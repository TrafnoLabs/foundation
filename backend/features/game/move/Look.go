package gamemove

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelooks "github.com/SgtFlame/foundation/backend/features/game/looks"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Look is what the person sees before they move games.
type Look struct {
	Games []Seen `json:"games"`
	// Problem is why they cannot be moved now, whichever the tenant.
	Problem string  `json:"problem,omitempty"`
	Tenants []Place `json:"tenants"`
	// With are the other games kept in repositories through the same
	// connections, which may go along.
	With        []Named    `json:"with"`
	Connections []SeenConn `json:"connections"`
	// Story tells that one of them is beside a story, which stays.
	Story bool `json:"story,omitempty"`
}

// Seen is a game that is to be moved.
type Seen struct {
	Named
	Repository string `json:"repository,omitempty"` // owner/name
}

// SeenConn is a connection that goes along. One with Stays is used here by
// what it names too, so this tenant keeps it.
type SeenConn struct {
	Name  string `json:"name"`
	Stays string `json:"stays,omitempty"`
}

// Place is a tenant they could go to.
type Place struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Problem string `json:"problem,omitempty"` // why they cannot go there
}

// subject is the games a person may move, as they are now.
type subject struct {
	games []Seen
	links map[string]game.Repo // every game in a repository here, by its id
	conns []used
	gone  bool // one is linked through a connection that is not there any more
}

type used struct {
	connections.Connection
	by string // what else uses it here
}

func (s subject) has(id string) bool {
	return slices.ContainsFunc(s.games, func(g Seen) bool { return g.ID == id })
}

// mayMove refuses who may not take games out of a tenant, or put them in.
func mayMove(args features.ServiceArgs) error {
	p := args.Principal
	for _, action := range []string{"game.read", "game.write", "game.link"} {
		if err := authz.Check(args.Context(), p, action, game.Resource(p)).Err(action, game.Resource(p)); err != nil {
			return err
		}
	}
	return nil
}

// subject finds the games, and refuses who may not move them.
func (d Deps) subject(args features.ServiceArgs, ids []string) (subject, error) {
	ctx, p := args.Context(), args.Principal
	s := subject{links: map[string]game.Repo{}}
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || p.WithinTenant {
		return s, log.Code("not_a_person").With("status", http.StatusForbidden).New("only a person moves games")
	}
	if mayMove(args) != nil {
		return s, log.Code("not_yours").With("status", http.StatusForbidden).Public("Moving a game is for an administrator who may change games.").New("moving games without the right to")
	}
	for _, pr := range []string{game.GamesProjector, game.RepoProjector} {
		if err := d.Projections.Settle(ctx, p.TenantID, pr); err != nil {
			return s, log.Wrap(err)
		}
	}
	for _, id := range ids {
		if s.has(id) {
			continue
		}
		g, ok, err := d.gameOf(ctx, p.TenantID, id)
		if err != nil {
			return s, err
		}
		if !ok || g.Deleted {
			return s, log.Code("game_not_found").With("status", http.StatusNotFound).New("there is no such game")
		}
		s.games = append(s.games, Seen{Named: Named{ID: id, Title: g.Title}})
	}
	err := d.values(ctx, p.TenantID, game.RepoProjector, game.RepoType, func(raw json.RawMessage) error {
		var r game.Repo
		if json.Unmarshal(raw, &r) == nil && !r.Unlinked {
			if g, ok, err := d.gameOf(ctx, p.TenantID, r.Game); err != nil {
				return err
			} else if ok && !g.Deleted {
				s.links[r.Game] = r
			}
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	for i, g := range s.games {
		r, ok := s.links[g.ID]
		if !ok {
			continue
		}
		s.games[i].Repository = r.Repository
		if slices.ContainsFunc(s.conns, func(c used) bool { return c.ID == r.Connection }) {
			continue
		}
		c, ok, err := connections.Get(ctx, d.Connections.Projections, p.TenantID, r.Connection)
		if err != nil {
			return s, err
		}
		if !ok {
			s.gone = true
			continue
		}
		by, err := d.alsoUsed(args, s, c.ID)
		if err != nil {
			return s, err
		}
		s.conns = append(s.conns, used{c, by})
	}
	return s, nil
}

func (d Deps) gameOf(ctx context.Context, tenant uint64, id string) (g game.Game, ok bool, err error) {
	if !live.ValidToken(id) {
		return g, false, nil
	}
	v, ok, err := d.Projections.Get(ctx, tenant, game.GamesProjector, game.GameType+"."+id)
	if err != nil || !ok {
		return g, false, log.Wrap(err)
	}
	return g, json.Unmarshal(v.Value, &g) == nil, nil
}

// values gives fn every value of a projection's type.
func (d Deps) values(ctx context.Context, tenant uint64, projector, typ string, fn func(json.RawMessage) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	entries, err := d.Projections.Watch(ctx, tenant, projector, typ+".*")
	if err != nil {
		return log.Wrap(err)
	}
	for e := range entries {
		if e == nil {
			break
		}
		if !e.Deleted {
			if err := fn(e.Value.Value); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// alsoUsed names what else here uses a connection, empty for nothing.
func (d Deps) alsoUsed(args features.ServiceArgs, s subject, id string) (string, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	for g, r := range s.links {
		if r.Connection == id && !s.has(g) {
			of, _, err := d.gameOf(ctx, tenant, g)
			return "The game “" + of.Title + "”", err
		}
	}
	types, err := data.PublishedTypes(ctx, d.Records, tenant)
	if err != nil {
		return "", log.Wrap(err)
	}
	for _, e := range types {
		var fields []string
		for _, f := range e.Fields {
			if item, _ := records.ItemOf(f); f.Type == "connection" || item.Type == "connection" {
				fields = append(fields, f.ID)
			}
		}
		if len(fields) == 0 {
			continue
		}
		recs, err := data.RecordsOf(d.Records, tenant, e.ID)
		if err != nil {
			return "", log.Wrap(err)
		}
		for _, r := range recs {
			for _, f := range fields {
				if strings.Contains(string(r[f]), strconv.Quote(id)) {
					return "Something else here (" + e.Name + ")", nil
				}
			}
		}
	}
	return "", nil
}

// making refuses while a model or a picture is being made for a game: what
// was paid for would come to nothing.
func (d Deps) making(ctx context.Context, tenant uint64, games map[string]bool) error {
	for projector, typ := range map[string]string{gamelooks.Projector: gamelooks.Type, gamelooks.PicturesProjector: gamelooks.PicturesType} {
		if _, ok := d.Projections.Projector(projector); !ok {
			continue
		}
		if err := d.Projections.Settle(ctx, tenant, projector); err != nil {
			return log.Wrap(err)
		}
		if err := d.values(ctx, tenant, projector, typ, func(raw json.RawMessage) error {
			var l struct {
				Game, Step string
				Ask        *struct{ Step string }
			}
			if json.Unmarshal(raw, &l) == nil && games[l.Game] && (l.Step == gamelooks.StepMaking || l.Step == gamelooks.StepReviewing || l.Ask != nil && l.Ask.Step == gamelooks.StepMaking) {
				return why("A picture or a model is being made for it. Wait for it, or stop it, first.")
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// blocked is why the games cannot be moved now, wherever they go.
func (d Deps) blocked(args features.ServiceArgs, s subject) error {
	ctx, tenant := args.Context(), args.Principal.TenantID
	tenants, err := d.Tenants(ctx, args.Principal.UserID)
	if err != nil {
		return err
	}
	for _, t := range tenants {
		if t.ID == tenant && t.KeepsIn {
			return why("Copying out of %s is turned off, and that holds for games too. Its Owner decides that.", t.Name)
		}
	}
	if s.gone {
		return why("A connection to a repository is gone. Take the game out of its repository first.")
	}
	games := map[string]bool{}
	for _, g := range s.games {
		games[g.ID] = true
	}
	for _, c := range s.conns {
		if err := connections.CheckAccess(args, c.Connection, "manage"); err != nil {
			return why("You may not manage the connection “%s” its repository is reached through. Take the game out of its repository first, or ask whose it is.", c.Name)
		}
		if connections.Usable(c.Connection) != "" {
			return why("The connection “%s” does not work now. Put it right first, so that it works after the move.", c.Name)
		}
		if _, signed := c.Secrets[connections.OAuthSecret]; signed && c.by != "" {
			return why("%s uses the connection “%s” too, and it is a sign-in that cannot be in two places. Move them together, or give one a connection of its own.", c.by, c.Name)
		}
	}
	return d.making(ctx, tenant, games)
}

// fits is why the games cannot go to a tenant.
func (d Deps) fits(args features.ServiceArgs, s subject, t Tenant) error {
	if t.Asks {
		return why("It asks for two-factor sign-in. Set that up in Account › Security first.")
	}
	ctx, to := args.Context(), t.ID
	there := person(ctx, to, args.Principal.UserID)
	if d.Installed != nil && !d.Installed(ctx, to) {
		return why("The Game Builder is not installed there.")
	}
	if mayMove(there) != nil {
		return why("You may not make games there.")
	}
	var areas, worlds []string
	games := map[string]bool{}
	for _, g := range s.games {
		games[g.ID] = true
		if err := d.Projections.Settle(ctx, to, game.GamesProjector); err != nil {
			return log.Wrap(err)
		}
		have, ok, err := d.gameOf(ctx, to, g.ID)
		if err != nil {
			return err
		}
		if ok && have.Deleted {
			return why("It had a game with the id %s, which was deleted there and can still be brought back. Two games cannot have one id.", g.ID)
		}
		if ok {
			return why("It has a game with the id %s already: “%s”.", g.ID, have.Title)
		}
	}
	areas, worlds, err := d.placesOf(ctx, args.Principal.TenantID, games)
	if err != nil {
		return err
	}
	for projector, keys := range map[string][]string{game.AreasProjector: areas, game.WorldsProjector: worlds} {
		typ := map[string]string{game.AreasProjector: game.AreaType, game.WorldsProjector: game.WorldType}[projector]
		for _, id := range keys {
			if _, ok, err := d.Projections.Get(ctx, to, projector, typ+"."+id); err != nil {
				return log.Wrap(err)
			} else if ok {
				return why("It has an area or a world of the game already.")
			}
		}
	}
	for _, c := range s.conns {
		have, ok, err := connections.Get(ctx, d.Connections.Projections, to, c.ID)
		if err != nil {
			return err
		}
		if ok {
			if d.Connections.CheckUse(there, have) != nil || connections.Usable(have) != "" {
				return why("It has the connection “%s” already, and you cannot use it there.", c.Name)
			}
			continue
		}
		if !authz.Check(ctx, there.Principal, "connection.manage", connections.Parent(to, "user:"+strconv.FormatUint(there.Principal.UserID, 10), "")).Allowed {
			return why("You may not make connections there.")
		}
		same, provider, err := d.sameApp(args, c.ID, there)
		if err != nil {
			return err
		}
		if !same {
			return why("It signs in to %s in another way than this tenant, so the sign-in would not work there.", provider)
		}
	}
	return nil
}

// told puts a refusal's words where they are shown; another error is one.
func told(err error, into *string) error {
	if msg, ok := isWhy(err); ok {
		*into = msg
		return nil
	}
	return err
}

// Inspect looks at games a person thinks of moving.
func Inspect(args features.ServiceArgs, d Deps, games []string) (Look, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	s, err := d.subject(args, games)
	if err != nil {
		return Look{}, err
	}
	out := Look{Games: s.games, Tenants: []Place{}, With: []Named{}, Connections: []SeenConn{}}
	if err := told(d.blocked(args, s), &out.Problem); err != nil {
		return out, err
	}
	for id, r := range s.links {
		if !s.has(id) && slices.ContainsFunc(s.conns, func(c used) bool { return c.ID == r.Connection }) {
			g, _, err := d.gameOf(ctx, tenant, id)
			if err != nil {
				return out, err
			}
			out.With = append(out.With, Named{ID: id, Title: g.Title})
		}
	}
	slices.SortFunc(out.With, func(a, b Named) int { return strings.Compare(a.Title+a.ID, b.Title+b.ID) })
	for _, c := range s.conns {
		out.Connections = append(out.Connections, SeenConn{Name: c.Name, Stays: c.by})
	}
	if _, ok := d.Projections.Projector(gamelore.Projector); ok {
		for _, g := range s.games {
			v, ok, err := d.Projections.Get(ctx, tenant, gamelore.Projector, gamelore.Type+"."+g.ID)
			if err != nil {
				return out, log.Wrap(err)
			}
			out.Story = out.Story || ok && len(v.Value) > 0
		}
	}
	tenants, err := d.Tenants(ctx, args.Principal.UserID)
	if err != nil {
		return out, err
	}
	for _, t := range tenants {
		if t.ID == tenant {
			continue
		}
		p := Place{ID: strconv.FormatUint(t.ID, 10), Name: t.Name}
		if err := told(d.fits(args, s, t), &p.Problem); err != nil {
			return out, err
		}
		out.Tenants = append(out.Tenants, p)
	}
	return out, nil
}

// Start begins to move games, once everything is looked at again, and gives
// the move's id.
func Start(args features.ServiceArgs, d Deps, games []string, to uint64) (string, error) {
	ctx, p := args.Context(), args.Principal
	s, err := d.subject(args, games)
	if err != nil {
		return "", err
	}
	if d.held() {
		return "", why("This server was restored from a backup and its work is on hold. Try again once an administrator has let it go on.")
	}
	tenants, err := d.Tenants(ctx, p.UserID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(tenants, func(t Tenant) bool { return t.ID == to })
	if to == p.TenantID || i < 0 {
		return "", log.Code("tenant_not_found").With("status", http.StatusNotFound).New("you are not a member of that tenant")
	}
	if len(s.conns) > 0 {
		if err := identity.MayKeepSecrets(ctx, p); err != nil {
			return "", err
		}
	}
	// One that is being moved holds its id there already, so this first
	kv, err := open(ctx, d.JetStream)
	if err != nil {
		return "", err
	}
	busy, err := all(ctx, d.JetStream, kv, "")
	if err != nil {
		return "", err
	}
	for _, m := range busy {
		if m.Phase == PhaseDone || m.From != p.TenantID && m.To != p.TenantID && m.To != to && m.From != to {
			continue
		}
		for _, g := range s.games {
			if !m.has(g.ID) {
				continue
			}
			if m.Outcome != "" {
				return "", why("What an earlier move of “%s” left behind is still being removed. Try again in a few minutes.", g.Title)
			}
			return "", why("“%s” is being moved already.", g.Title)
		}
	}
	if err := d.blocked(args, s); err != nil {
		return "", err
	}
	if err := d.fits(args, s, tenants[i]); err != nil {
		return "", err
	}
	m := Move{ID: strconv.FormatUint(features.NewTSID(), 10), User: p.UserID, From: p.TenantID, To: to, Phase: PhasePrepare, Started: now()}
	for _, g := range s.games {
		m.Games = append(m.Games, g.Named)
	}
	for _, c := range s.conns {
		_, there, err := connections.Get(ctx, d.Connections.Projections, to, c.ID)
		if err != nil {
			return "", err
		}
		m.Conns = append(m.Conns, Conn{ID: c.ID, Paused: c.Options.Paused, Stays: c.by != "", There: there})
	}
	_, err = change(ctx, kv, key(p.UserID, m.ID), func(as *Move) error { *as = m; return nil })
	return m.ID, err
}

// Stop stops a move of the caller's own that has not taken place yet.
func Stop(args features.ServiceArgs, d Deps, id string) error {
	ctx, p := args.Context(), args.Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return log.Code("not_a_person").With("status", http.StatusForbidden).New("only a person stops a move")
	}
	kv, err := open(ctx, d.JetStream)
	if err != nil {
		return err
	}
	_, err = change(ctx, kv, key(p.UserID, id), func(m *Move) error {
		if m.Started.IsZero() {
			return log.Code("move_not_found").With("status", http.StatusNotFound).New("there is no such move")
		}
		if m.Cancel && m.Outcome == "" {
			return nil
		}
		if !m.Stoppable() {
			return why("It is too late to stop it: what was moved is in the other tenant already.")
		}
		m.Cancel = true
		return nil
	})
	return err
}
