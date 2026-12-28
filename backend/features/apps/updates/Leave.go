package updates

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Place is one place an update changes, as diff.Places writes it.
type Place struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Path string `json:"path"`
}

func (p Place) key() string { return p.Type + "." + p.ID }

// Decision is what a tenant takes of an update (forge 97d-1). Undecided is
// the zero value: all of it, but for what was left before and is still as
// it was then.
type Decision struct {
	Made  bool
	Leave []Place
}

// Change is some places of an update that go together, for a person to
// take or leave: those that make one sentence of the requirements true.
type Change struct {
	ID     string  `json:"id"`
	Places []Place `json:"places"`
}

// Choice is what a person chose of an update, by the changes it was shown
// as.
type Choice struct {
	Decided  bool     `json:"decided,omitempty"`  // else what was left before stays left
	Changes  []Change `json:"changes,omitempty"`  // the update's
	Declined []string `json:"declined,omitempty"` // of them, by id
	// Back takes the last update back instead.
	Back bool `json:"back,omitempty"`
}

func (c Choice) decision(more ...string) Decision {
	d := Decision{Made: c.Decided}
	for _, x := range c.Changes {
		if slices.Contains(c.Declined, x.ID) || slices.Contains(more, x.ID) {
			d.Leave = append(d.Leave, x.Places...)
		}
	}
	return d
}

// Decision is the choice as places to leave.
func (c Choice) Decision() Decision { return c.decision() }

// Without is the package without the places the tenant leaves: a release in
// which they are as the tenant last took them. The vendor branch then
// holds what was taken, so what was left is asked about again with every
// later package, and never merged by itself.
func (p Package) Without(a branches.App, d Decision) (Package, error) {
	leave := map[string][]string{}
	was := map[string]string{}
	if d.Made {
		for _, l := range d.Leave {
			leave[l.key()] = append(leave[l.key()], l.Path)
		}
	} else {
		for _, l := range a.Vendor.Left {
			k := l.Type + "." + l.ID
			leave[k] = append(leave[k], l.Path)
			was[k+" "+l.Path] = l.Hash
		}
	}
	if len(leave) == 0 {
		return p, nil
	}
	out := p
	out.Parts, out.left = nil, nil
	for _, s := range p.Parts {
		k := s.Key()
		if len(leave[k]) == 0 {
			out.Parts = append(out.Parts, s)
			continue
		}
		taken := a.Taken.Parts[k].Value
		from, to := diff.Definition(s.Type, taken), diff.Definition(s.Type, s.State)
		def, left := diff.Some(s.Type, s.ID, from, to, leave[k])
		if !d.Made {
			// What has changed since it was left is not left any more
			now := slices.DeleteFunc(slices.Clone(leave[k]), func(path string) bool { return hash(left[path]) != was[k+" "+path] })
			def, left = diff.Some(s.Type, s.ID, from, to, now)
		}
		for _, path := range sorted(left) {
			out.left = append(out.left, branches.LeftPlace{Type: s.Type, ID: s.ID, Path: path, Hash: hash(left[path])})
		}
		if def == nil {
			continue // a new part, left
		}
		state, err := diff.WithDefinition(s.Type, s.State, def)
		if err != nil {
			return out, log.Wrap(err)
		}
		s.State = state
		out.Parts = append(out.Parts, s)
	}
	if len(out.left) > 0 {
		out.Digest += "-" + hash(out.left)
	}
	return out, nil
}

func hash(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:4])
}

func sorted[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// places are where the package differs from what the tenant last took.
func (p Package) places(a branches.App) []Place {
	out := []Place{}
	for _, s := range p.Parts {
		for _, path := range diff.Places(s.Type, s.ID, diff.Definition(s.Type, a.Taken.Parts[s.Key()].Value), diff.Definition(s.Type, s.State)) {
			out = append(out, Place{Type: s.Type, ID: s.ID, Path: path})
		}
	}
	return out
}

// lines say what the package changes at the places alone.
func (p Package) lines(a branches.App, at []Place) ([]Group, error) {
	var rest []Place
	for _, x := range p.places(a) {
		if !slices.Contains(at, x) {
			rest = append(rest, x)
		}
	}
	only, err := p.Without(a, Decision{Made: true, Leave: rest})
	if err != nil {
		return nil, err
	}
	out := []Group{}
	for _, s := range only.Parts {
		was := a.Taken.Parts[s.Key()].Value
		if g := group(s.Type, s.ID, diff.Part(s.Type, s.ID, was, s.State), was, s.State); len(g.Lines) > 0 {
			out = append(out, g)
		}
	}
	return out, nil
}

// along are the other changes that must be left with those in leave, for
// the application to stand: what shows a part cannot come without it. why
// is what is wrong when leaving them is not enough. args' context carries
// the dry run the package was worked out in.
func (p Package) along(args features.ServiceArgs, d Deps, a branches.App, all []Change, leave []string, picks []Pick) (along, why []string, err error) {
	along = []string{}
	gone := func(id string) bool { return slices.Contains(leave, id) || slices.Contains(along, id) }
	check := func(more string) ([]string, error) {
		var at []Place
		for _, c := range all {
			if gone(c.ID) || c.ID == more {
				at = append(at, c.Places...)
			}
		}
		some, err := p.Without(a, Decision{Made: true, Leave: at})
		if err != nil {
			return nil, err
		}
		return some.stands(args, d, a, picks)
	}
	if len(leave) == 0 {
		return along, nil, nil
	}
	// One that is only within others that are left
	for _, c := range all {
		if !gone(c.ID) && len(c.Places) > 0 && !slices.ContainsFunc(c.Places, func(x Place) bool {
			return !slices.ContainsFunc(all, func(o Change) bool {
				return gone(o.ID) && slices.ContainsFunc(o.Places, func(y Place) bool { return x.key() == y.key() && x.Path != y.Path && diff.Within(x.Path, y.Path) })
			})
		}) {
			along = append(along, c.ID)
		}
	}
	if why, err = check(""); err != nil || len(why) == 0 {
		return along, nil, err
	}
	for {
		best, left := "", why
		for _, c := range all {
			if gone(c.ID) {
				continue
			}
			w, err := check(c.ID)
			if err != nil {
				return along, nil, err
			}
			if len(w) < len(left) {
				best, left = c.ID, w
			}
			if len(w) == 0 {
				break
			}
		}
		if best == "" {
			return along, why, nil
		}
		along, why = append(along, best), left
		if len(why) == 0 {
			return along, nil, nil
		}
	}
}

// stands tells what would keep the app from being published with the
// package taken.
func (p Package) stands(args features.ServiceArgs, d Deps, a branches.App, picks []Pick) ([]string, error) {
	parts, err := p.update(a, false, keep(p.App, picks))
	if err != nil {
		return nil, log.Wrap(err)
	}
	after := map[string]json.RawMessage{}
	for _, m := range parts {
		if !m.Removed {
			after[m.Type+"."+m.ID] = m.Candidate
		}
	}
	raw, err := json.Marshal(map[string]any{"parts": after})
	if err != nil {
		return nil, log.Wrap(err)
	}
	id := fmt.Sprintf("update-check-%d", features.NewTSID())
	res := d.Bus.Execute(bus.Request{ServiceArgs: args, ID: id, RequestID: id, Type: "app.update.check", Target: p.App, App: p.App, Args: raw})
	if res.Common.Code < 300 {
		return nil, nil
	}
	if len(res.Problems) == 0 {
		return nil, &refused{command: "app.update.check", res: res}
	}
	var out []string
	for _, x := range res.Problems {
		out = append(out, x.Message)
	}
	return out, nil
}

// Stage puts the app as the package would leave it, without the changes
// left and those along with them, on a branch of drafts that is only looked
// at. A place both changed is as picked, else as the tenant has it. With
// work it is a new branch, for a change to be made on over the update
// before anybody takes it (forge 97d-2); one that is there stays as it is.
func Stage(args features.ServiceArgs, d Deps, a branches.App, p Package, picks []Pick, c Choice, along []string, branch string, work bool) error {
	some := p
	if !c.Back {
		var err error
		if some, err = p.Without(a, c.decision(along...)); err != nil {
			return err
		}
	}
	merged, err := some.update(a, false, keep(p.App, picks))
	if err != nil {
		return log.Wrap(err)
	}
	after := map[string]branches.ShippedPart{}
	for _, x := range a.Now {
		after[x.Key()] = branches.ShippedPart{Type: x.Type, ID: x.ID, State: x.Value}
	}
	for _, m := range merged {
		k := m.Type + "." + m.ID
		delete(after, k)
		if !m.Removed {
			after[k] = branches.ShippedPart{Type: m.Type, ID: m.ID, State: m.Candidate}
		}
	}
	parts := []branches.ShippedPart{}
	for _, k := range sorted(after) {
		parts = append(parts, after[k])
	}
	t := &taking{args: args, d: d, p: p, run: features.NewTSID()}
	_, err = t.send("app.update.stage", "", map[string]any{"app": p.App, "branch": branch, "title": p.Title + " after the update", "parts": parts, "work": work})
	if work && is(err, "branch_exists") {
		return nil
	}
	return err
}

// Back is what takes the last update of an app back (forge 97d-1): what
// the tenant had taken before it, as a package. Taking that undoes what the
// update did to the app, so what stood there comes back, the tenant's own
// too where they had taken Axiom's instead, what they changed since stays,
// and where that stands on the update it is a clash. Nil when there is none to take
// back.
func Back(args features.ServiceArgs, d Deps, a branches.App, title string) (*Package, error) {
	if a.Vendor.Name == "" || a.Vendor.Shipped == "" || strings.HasPrefix(a.Vendor.Shipped, branches.BackDigest) {
		return nil, nil
	}
	parts, commit, err := branches.VendorBefore(args.Context(), d.Projections, args.Principal.TenantID, a.Vendor)
	if err != nil || commit == "" {
		return nil, log.Wrap(err)
	}
	left, before, err := branches.Undoing(args.Context(), d.Projections, args.Principal.TenantID, a)
	if err != nil {
		return nil, log.Wrap(err)
	}
	return &Package{App: a.Vendor.App, Title: title, undoes: left, before: before, Digest: branches.BackDigest + hash([]string{commit, a.Vendor.Head}), Parts: parts, isBack: true}, nil
}
