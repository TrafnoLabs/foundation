package gamemove

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelooks "github.com/SgtFlame/foundation/backend/features/game/looks"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// At most this many events, or about this much of them, in one commit.
const (
	batchEvents = 200
	batchBytes  = 2 << 20
)

// fromHeader names, on an event copied here, the move and the sequence it
// had in the tenant it is from: a move that goes on after a restart knows
// from it what is there.
const fromHeader = "Foundation-Moved-From"

// Everything a game is made of, in the order it goes. The game itself and
// its commits are last: with them it is there. Its commits name the parts
// they hold by sequence, so those are there before.
var (
	partTypes = map[live.Area][]string{
		live.AreaDefinitions: {game.PartType, game.AreaType, game.WorldType},
		game.Area:            {game.StoryType, game.TerrainType, game.ShipType, gamelooks.Type, gamelooks.PicturesType},
	}
	gameTypes = []string{game.GameType, branches.TargetType, branches.CommitType, branches.MergeType}
	linkTypes = []string{game.RepoType}
	// loreTypes is the link to a story, which stays the other tenant's
	loreTypes = []string{gamelore.Type}
)

// scope tells which targets are the games'.
type scope struct {
	games  map[string]bool
	areas  map[string]bool
	worlds map[string]bool
	ships  map[string]bool // found as their events are read: each names its world
}

func scopeOf(m Move) *scope {
	s := &scope{games: map[string]bool{}, areas: map[string]bool{}, worlds: map[string]bool{}, ships: map[string]bool{}}
	for _, g := range m.Games {
		s.games[g.ID] = true
	}
	for _, id := range m.Areas {
		s.areas[id] = true
	}
	for _, id := range m.Worlds {
		s.worlds[id] = true
	}
	return s
}

// owned is whether a branch owner is one of the games.
func (s *scope) owned(app string) bool {
	for g := range s.games {
		if app == game.BranchOwner(g) {
			return true
		}
	}
	return false
}

// holds tells whether an event is about the games.
func (s *scope) holds(e live.Event) bool {
	id, branch := live.SplitBranchID(e.Target.ID)
	first, _, _ := strings.Cut(id, "_") // a game's id holds no _
	switch e.Target.Type {
	case game.GameType, game.RepoType, gamelore.Type:
		return s.games[id]
	case game.PartType, gamelooks.Type, gamelooks.PicturesType:
		return s.games[first]
	case game.AreaType, game.StoryType:
		if !branch.IsMain() {
			return s.owned(branch.App)
		}
		return s.areas[id]
	case game.WorldType, game.TerrainType:
		return s.worlds[id]
	case game.ShipType:
		var d struct {
			World string `json:"world"`
		}
		if json.Unmarshal(e.Data, &d) == nil && s.worlds[d.World] {
			s.ships[id] = true
		}
		return s.ships[id]
	case branches.TargetType:
		app, _ := branches.SplitKey(e.Target.ID)
		return s.owned(app)
	case branches.CommitType:
		return s.owned(branches.AppOfCommit(e.Target.ID))
	case branches.MergeType:
		return s.owned(branches.AppOfMerge(e.Target.ID))
	}
	return false
}

// placesOf are the areas and the worlds of some games, by id, deleted ones
// too.
func (d Deps) placesOf(ctx context.Context, tenant uint64, games map[string]bool) (areas, worlds []string, err error) {
	of := func(projector, typ string) ([]string, error) {
		if err := d.Projections.Settle(ctx, tenant, projector); err != nil {
			return nil, log.Wrap(err)
		}
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		entries, err := d.Projections.Watch(ctx, tenant, projector, typ+".*")
		if err != nil {
			return nil, log.Wrap(err)
		}
		var out []string
		for e := range entries {
			if e == nil {
				break
			}
			var v struct{ ID, Game string }
			if !e.Deleted && json.Unmarshal(e.Value.Value, &v) == nil && games[v.Game] {
				out = append(out, v.ID)
			}
		}
		slices.Sort(out)
		return out, ctx.Err()
	}
	if areas, err = of(game.AreasProjector, game.AreaType); err == nil {
		worlds, err = of(game.WorldsProjector, game.WorldType)
	}
	return areas, worlds, err
}

// each gives fn every event of some types of a tenant, in the order they
// were committed, up to those there when it begins.
func (d Deps) each(ctx context.Context, tenant uint64, area live.Area, types []string, fn func(e live.Event, msg jetstream.Msg) error) error {
	stream, err := d.Projections.Stream(ctx, tenant, area)
	if err != nil {
		return log.Wrap(err)
	}
	var last uint64
	filters := make([]string, len(types))
	for i, typ := range types {
		filters[i] = live.Target{Area: area, Type: typ, ID: "*"}.Subjects(tenant)
		m, err := stream.GetLastMsgForSubject(ctx, filters[i])
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue
		}
		if err != nil {
			return log.Wrap(err)
		}
		last = max(last, m.Sequence)
	}
	if last == 0 {
		return nil
	}
	cons, err := stream.OrderedConsumer(ctx, jetstream.OrderedConsumerConfig{FilterSubjects: filters})
	if err != nil {
		return log.Wrap(err)
	}
	for {
		batch, err := cons.Fetch(1000, jetstream.FetchMaxWait(5*time.Second))
		if err != nil {
			return log.Wrap(err)
		}
		n := 0
		for msg := range batch.Messages() {
			n++
			meta, err := msg.Metadata()
			if err != nil {
				return log.Wrap(err)
			}
			if meta.Sequence.Stream > last {
				return nil
			}
			var e live.Event
			if err := json.Unmarshal(msg.Data(), &e); err != nil {
				return log.Wrapf(err, "event %d cannot be read", meta.Sequence.Stream)
			}
			e.Stream, e.Seq = meta.Stream, meta.Sequence.Stream
			if err := fn(e, msg); err != nil {
				return err
			}
			if e.Seq == last {
				return nil
			}
		}
		if err := batch.Error(); err != nil {
			return log.Wrap(err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n == 0 {
			return log.Errorf("the events of the %s could not be read to their end", area)
		}
	}
}

// landed is what is in the other tenant of the events of one area.
type landed struct {
	at   map[uint64]uint64 // the sequence of each that was copied, by its own here
	last map[string]uint64 // each target's last event, by the target's key
}

func (w *work) landedIn(area live.Area) (*landed, error) {
	if l := w.landed[area]; l != nil {
		return l, nil
	}
	types := slices.Clone(partTypes[area])
	if area == live.AreaDefinitions {
		types = slices.Concat(types, gameTypes, linkTypes)
	}
	l := &landed{at: map[uint64]uint64{}, last: map[string]uint64{}}
	err := w.d.each(w.ctx, w.m.To, area, types, func(e live.Event, msg jetstream.Msg) error {
		l.last[e.Target.Key()] = e.Seq
		if from, ok := strings.CutPrefix(msg.Headers().Get(fromHeader), w.m.ID+":"); ok {
			n, err := strconv.ParseUint(from, 10, 64)
			if err != nil {
				return log.Wrap(err)
			}
			l.at[n] = e.Seq
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	w.landed[area] = l
	return l, nil
}

// goes tells whether an event of the games goes along: not the place in a
// story of somebody the other tenant does not know, nor the deletion the
// move itself makes here.
func (w *work) goes(e live.Event) bool {
	switch e.Target.Type {
	case game.GameType:
		return !(e.Type == game.EventDeleted && e.Moved() && !e.Carried)
	case game.StoryType:
		if e.UserID == 0 || e.UserID == w.m.User || w.d.Member == nil {
			return true
		}
		in, ok := w.members[e.UserID]
		if !ok {
			in = w.d.Member(w.ctx, w.m.To, e.UserID)
			w.members[e.UserID] = in
		}
		return in
	}
	return true
}

// pass copies the events of some types that are not there yet, and the
// files they name, and gives how many it copied.
func (w *work) pass(area live.Area, types []string, progress func(n int) error) (int, error) {
	l, err := w.landedIn(area)
	if err != nil {
		return 0, err
	}
	js, err := w.d.Projections.JetStreamFor(w.ctx, w.m.To)
	if err != nil {
		return 0, log.Wrap(err)
	}
	s, total := scopeOf(w.m), 0
	var msgs []*nats.Msg
	var seqs []uint64
	size := 0
	waiting := map[uint64]bool{}
	checked := map[string]bool{}
	flush := func() error {
		if len(msgs) == 0 {
			return nil
		}
		ack, err := project.PublishBatch(w.ctx, js.Conn(), msgs)
		if err != nil {
			delete(w.landed, area) // what is there is looked at again
			return log.Wrapf(err, "%d events of a game cannot be copied", len(msgs))
		}
		first := ack.Seq - uint64(len(msgs)) + 1
		for i, seq := range seqs {
			l.at[seq] = first + uint64(i)
			_, t, _, _ := live.TargetOf(msgs[i].Subject)
			l.last[t.Key()] = first + uint64(i)
		}
		n := len(msgs)
		total += n
		msgs, seqs, size = nil, nil, 0
		clear(waiting)
		clear(checked)
		return progress(n)
	}
	err = w.d.each(w.ctx, w.m.From, area, types, func(e live.Event, _ jetstream.Msg) error {
		if !s.holds(e) || l.at[e.Seq] != 0 || !w.goes(e) {
			return nil
		}
		for _, seq := range names(e) {
			if waiting[seq] {
				if err := flush(); err != nil {
					return err
				}
				break
			}
		}
		if err := w.files(e); err != nil {
			return err
		}
		raw, err := json.Marshal(w.carried(e, l.at))
		if err != nil {
			return log.Wrap(err)
		}
		if len(msgs) > 0 && size+len(raw) > batchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		m := nats.NewMsg(e.Target.Subject(w.m.To, e.Type))
		m.Data = raw
		m.Header.Set(fromHeader, fmt.Sprintf("%s:%d", w.m.ID, e.Seq))
		m.Header.Set(jetstream.ExpectedStreamHeader, live.StreamName(w.m.To, area))
		if k := e.Target.Key(); !checked[k] {
			checked[k] = true
			m.Header.Set(jetstream.ExpectedLastSubjSeqHeader, strconv.FormatUint(l.last[k], 10))
			m.Header.Set(jetstream.ExpectedLastSubjSeqSubjHeader, e.Target.Subjects(w.m.To))
		}
		msgs, seqs, size = append(msgs, m), append(seqs, e.Seq), size+len(raw)
		waiting[e.Seq] = true
		if len(msgs) >= batchEvents {
			return flush()
		}
		return nil
	})
	if err != nil {
		return total, err
	}
	return total, flush()
}

// carried is an event as it is in the other tenant: as it was, but for what
// was only for the tenant it is from, its operation's undo and its jobs, and
// with the sequences it names as they are there.
func (w *work) carried(e live.Event, at map[uint64]uint64) live.Event {
	e.TenantID, e.Carried = w.m.To, true
	e.Op, e.Jobs, e.Batch, e.RequestID = nil, nil, nil, ""
	switch {
	case e.Type == live.EventBranched:
		var b live.Branched
		if json.Unmarshal(e.Data, &b) == nil && b.From != 0 {
			b.From = at[b.From]
			e.Data, _ = json.Marshal(b)
		}
	case e.Target.Type == branches.CommitType:
		e.Data = reparted(e.Data, func(p branches.PartRef) (branches.PartRef, bool) {
			p.Seq = at[p.Seq]
			return p, p.Seq != 0 // an area that is another game's since stays
		})
	case e.Target.Type == game.RepoType && e.Type == game.EventRepoLinked:
		e.UserID, e.AgentID, e.OnBehalfOf = w.m.User, 0, 0 // whom the repository sees at work from now on
	}
	return e
}

// names are the sequences an event names, which are there before it.
func names(e live.Event) (out []uint64) {
	switch {
	case e.Type == live.EventBranched:
		var b live.Branched
		if json.Unmarshal(e.Data, &b) == nil && b.From != 0 {
			out = append(out, b.From)
		}
	case e.Target.Type == branches.CommitType:
		reparted(e.Data, func(p branches.PartRef) (branches.PartRef, bool) {
			out = append(out, p.Seq)
			return p, true
		})
	}
	return out
}

// reparted is a commit's event with each of its parts as fn gives it, and
// everything else as it is.
func reparted(raw json.RawMessage, fn func(branches.PartRef) (branches.PartRef, bool)) json.RawMessage {
	var all map[string]json.RawMessage
	var parts []branches.PartRef
	if json.Unmarshal(raw, &all) != nil || json.Unmarshal(all["parts"], &parts) != nil || parts == nil {
		return raw
	}
	out := []branches.PartRef{}
	for _, p := range parts {
		if p, ok := fn(p); ok {
			out = append(out, p)
		}
	}
	all["parts"], _ = json.Marshal(out)
	raw, _ = json.Marshal(all)
	return raw
}

var hash = regexp.MustCompile(`"[0-9a-f]{64}"`)

// hashes are what may name a file of a game in an event, by its bytes'
// hash.
func hashes(e live.Event) (out []string) {
	if !slices.Contains([]string{game.PartType, gamelooks.Type, gamelooks.PicturesType}, e.Target.Type) {
		return nil
	}
	for _, h := range hash.FindAll(e.Data, -1) {
		out = append(out, string(bytes.Trim(h, `"`)))
	}
	return out
}

// files copies the files an event names.
func (w *work) files(e live.Event) error {
	for _, h := range hashes(e) {
		if w.copied[h] {
			continue
		}
		if err := w.check(); err != nil {
			return err
		}
		if _, err := w.d.Files.CopyTo(w.ctx, w.m.From, w.m.To, h); err != nil {
			return err
		}
		w.copied[h] = true
	}
	return nil
}

// same refuses to go on while anything of the games is otherwise there than
// here: nothing is taken away before.
func (w *work) same() error {
	s := scopeOf(w.m)
	for _, look := range []struct {
		area       live.Area
		projectors []string
	}{
		{live.AreaDefinitions, []string{game.PartsProjector, game.AreasProjector, game.WorldsProjector}},
		{game.Area, []string{game.StoriesProjector, game.PacksProjector, game.PlayersProjector}},
	} {
		keys := map[string]map[string]bool{}
		for _, id := range look.projectors {
			keys[id] = map[string]bool{}
			for _, tenant := range []uint64{w.m.From, w.m.To} {
				if err := w.d.Projections.Settle(w.ctx, tenant, id); err != nil {
					return log.Wrap(err)
				}
			}
		}
		err := w.d.each(w.ctx, w.m.From, look.area, partTypes[look.area], func(e live.Event, _ jetstream.Msg) error {
			if !s.holds(e) || !w.goes(e) {
				return nil
			}
			for _, h := range hashes(e) {
				here, err := w.d.Files.Has(w.ctx, w.m.From, h)
				if err != nil || !here {
					return err
				}
				if there, err := w.d.Files.Has(w.ctx, w.m.To, h); err != nil || !there {
					return errors.Join(err, log.Errorf("a file of a game is not in the other tenant"))
				}
			}
			for _, id := range look.projectors {
				if k := w.d.keyIn(id, e); k != "" {
					keys[id][k] = true
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		for id, of := range keys {
			for k := range of {
				here, _, err := w.d.Projections.Get(w.ctx, w.m.From, id, k)
				if err != nil {
					return log.Wrap(err)
				}
				there, _, err := w.d.Projections.Get(w.ctx, w.m.To, id, k)
				if err != nil {
					return log.Wrap(err)
				}
				if !bytes.Equal(here.Value, there.Value) {
					return log.With("projector", id).With("key", k).Errorf("something of a game is not in the other tenant as it is here")
				}
			}
		}
	}
	return nil
}

// keyIn is the key an event has in a projection, "" for none.
func (d Deps) keyIn(projector string, e live.Event) string {
	pr, ok := d.Projections.Projector(projector)
	if !ok {
		return ""
	}
	return keyOf(pr, e)
}

func keyOf(pr live.Projector, e live.Event) string {
	if pr.Area != e.Target.Area || len(pr.Types) > 0 && !slices.Contains(pr.Types, e.Target.Type) {
		return ""
	}
	if pr.KeyOf != nil {
		return pr.KeyOf(e)
	}
	return e.Target.Key()
}
