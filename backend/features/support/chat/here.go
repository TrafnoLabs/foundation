package supportchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/calendar/when"
	"github.com/SgtFlame/foundation/backend/features/identity/guest/home"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// Who is there (forge 60j-2): whether the desk is, for the visitor, and what
// the visitor does, for the desk.

// VisitObject is the presence object of a ticket's visitor: an entry for
// each window they have open, and one, "writing", while they write.
func VisitObject(ticket string) string { return "supVisit." + ticket }

const writing = "writing"

// desk is what a visitor is told of who is there: whether somebody is, and
// when the hours begin again when it is outside of them.
type desk struct {
	Here bool   `json:"here"`
	Back string `json:"back,omitempty"`
	asks bool   // whether the desk asks how it went
}

type deskAt struct {
	desk
	at time.Time
}

// deskOf is whether somebody is there for a chat, at most Limits.Desk old,
// so that many windows of one chat ask once.
func (s *Server) deskOf(ctx context.Context, d Deps, ch chat) desk {
	id := fmt.Sprintf("%d.%s", ch.tenant, ch.ID)
	s.mu.Lock()
	had, ok := s.desks[id]
	s.mu.Unlock()
	if ok && time.Since(had.at) < d.Limits.withDefaults().Desk {
		return had.desk
	}
	got, err := there(ctx, d, ch, d.now())
	if err != nil {
		if ctx.Err() == nil {
			log.Error(ctx, err, "cannot tell who is there for a website chat")
		}
		return had.desk // what was known, or nobody: never a promise
	}
	got.asks = asks(ctx, d, ch)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.desks) > 1000 {
		clear(s.desks)
	}
	s.desks[id] = deskAt{got, time.Now()}
	return got
}

// hoursOf are the hours a chat keeps, or nil for around the clock.
func hoursOf(ctx context.Context, d Deps, ch chat, now time.Time) (*when.WorkingHours, error) {
	if ch.Hours == "" {
		return nil, nil
	}
	args := as(ctx, ch.tenant)
	r, _, err := data.Get(args, d.Records, entityPolicy, ch.Hours)
	if err != nil || r == nil {
		return nil, err
	}
	var set struct {
		Hours *struct {
			when.WorkingHours
			Always bool `json:"always"`
		} `json:"hours"`
		Holidays bool `json:"holidays"`
	}
	if !into(r, &set) || set.Hours == nil || set.Hours.Always {
		return nil, nil
	}
	hours := set.Hours.WorkingHours
	if set.Holidays {
		// a tenant without the People app has none
		if res, err := data.Find(args, d.Records, data.Query{Entity: entityHoliday, Limit: 1000}); err == nil {
			var list []when.Holiday
			into(res.Records, &list)
			off, err := when.Holidays(list, now.AddDate(0, 0, -2), now.Add(ahead))
			if err != nil {
				return nil, err
			}
			for _, o := range off {
				hours.Off = append(hours.Off, o.Date)
			}
		}
	}
	return &hours, nil
}

// ahead is how far the next opening is looked for.
const ahead = 60 * 24 * time.Hour

func there(ctx context.Context, d Deps, ch chat, now time.Time) (desk, error) {
	hours, err := hoursOf(ctx, d, ch, now)
	if err != nil {
		return desk{}, err
	}
	if hours != nil {
		open, err := hours.Within(when.Window{From: now, To: now.Add(ahead)})
		if err != nil {
			return desk{}, err
		}
		if len(open) == 0 {
			return desk{}, nil
		}
		if open[0].Start.After(now) {
			return desk{Back: open[0].Start.UTC().Format(time.RFC3339)}, nil
		}
	}
	if d.Presence == nil || d.Presence() == nil {
		return desk{Here: true}, nil
	}
	online, err := d.Presence().Users(ctx, ch.tenant)
	if err != nil {
		return desk{}, err
	}
	team, err := members(ctx, d, ch)
	if err != nil {
		return desk{}, err
	}
	if len(team) == 0 {
		return desk{Here: len(online) > 0}, nil
	}
	return desk{Here: slices.ContainsFunc(team, func(u uint64) bool { return online[u] })}, nil
}

// members are who answers a chat: its team, or every support team's people.
func members(ctx context.Context, d Deps, ch chat) ([]uint64, error) {
	q := data.Query{Entity: entityTeam, Limit: 500}
	if ch.Team != "" {
		q.Where = map[string]json.RawMessage{"_id": quote(ch.Team)}
	}
	res, err := data.Find(as(ctx, ch.tenant), d.Records, q)
	if err != nil {
		return nil, err
	}
	var teams []struct {
		Members []string `json:"members"`
	}
	into(res.Records, &teams)
	var out []uint64
	for _, t := range teams {
		for _, m := range t.Members {
			if id, err := strconv.ParseUint(m, 10, 64); err == nil {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// writes calls fn with the first name of whoever writes a reply on a ticket,
// "" when nobody does, until ctx ends. A note being written is not told.
func writes(ctx context.Context, d Deps, ch chat, ticket string, name func(string) string, fn func(string)) {
	if d.Presence == nil || !presence.ValidObject("record_supTicket."+ticket) {
		return
	}
	home.Follow(d.Subscriptions, as(ctx, ch.tenant), presence.QueryID, quote(map[string]any{"object": "record_supTicket." + ticket}), func(v any, ok bool) {
		if ctx.Err() != nil {
			return
		}
		var all []struct {
			UserID string `json:"userId"`
			Actor  string `json:"actor"`
			State  struct {
				Editing string `json:"editing"`
			} `json:"state"`
		}
		into(v, &all)
		who := ""
		for _, e := range all {
			if ok && e.Actor == "" && e.State.Editing == "reply" {
				if who = name(e.UserID); who == "" {
					who = "Support"
				}
				break
			}
		}
		fn(who)
	})
}

// present keeps a window in its ticket's presence until ctx ends.
func present(ctx context.Context, d Deps, ch chat, ticket string) {
	if d.Presence == nil || d.Presence() == nil {
		return
	}
	p, conn := d.Presence(), "window-"+strconv.FormatUint(features.NewTSID(), 10)
	who := features.AppPrincipal(ch.tenant, App)
	tick := time.NewTicker(presence.Refresh)
	defer tick.Stop()
	for {
		if err := p.Set(ctx, who, VisitObject(ticket), conn, nil); err != nil && ctx.Err() == nil {
			log.Error(ctx, err, "cannot say that a visitor is there")
		}
		select {
		case <-ctx.Done():
			gone, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			p.Clear(gone, ch.tenant, VisitObject(ticket), conn)
			return
		case <-tick.C:
		}
	}
}

// doing is what a window says of its visitor.
type doing struct {
	Writing *bool  `json:"writing"`
	Seen    string `json:"seen"` // the newest reply they have had before them
	Email   string `json:"email"`
	Name    string `json:"name"`
}

// here takes what the visitor does: that they write, what they have seen,
// and an email address given later.
func (s *Server) here(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	if rest.FromElsewhere(c.Request) {
		fail(c, http.StatusForbidden, "not_the_window", "this is for the chat's own window")
		return
	}
	ch, ok := s.find(c, d)
	if !ok {
		fail(c, http.StatusGone, "ended", "this chat has ended")
		return
	}
	key := c.GetHeader(KeyHeader)
	var m doing
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	if !visitorKey.MatchString(key) || json.NewDecoder(c.Request.Body).Decode(&m) != nil || m.Seen != "" && !recordID.MatchString(m.Seen) {
		fail(c, http.StatusBadRequest, "bad_request", "that could not be read")
		return
	}
	m.Name, m.Email = cut(m.Name, 100), strings.ToLower(strings.TrimSpace(m.Email))
	if m.Email != "" && !goodAddress(m.Email) {
		fail(c, http.StatusUnprocessableEntity, "bad_email", "this is not an email address")
		return
	}
	l := d.Limits.withDefaults()
	if !s.allow(c, d, ch, "here."+visitorOf(c, ch.tenant), l.Heres/60, l.Heres) {
		return
	}
	visit := visitOf(ch, key)
	had, err := conversations(ctx, d, ch, visit)
	if err != nil {
		s.trouble(c, err, "a visitor's conversations could not be read")
		return
	}
	if len(had) == 0 || had[len(had)-1].Spam {
		fail(c, http.StatusConflict, "not_started", "write a message first")
		return
	}
	last := had[len(had)-1]
	if m.Writing != nil && d.Presence != nil && d.Presence() != nil {
		p, on := d.Presence(), VisitObject(last.ID)
		if *m.Writing {
			if err := p.Set(ctx, features.AppPrincipal(ch.tenant, App), on, writing, nil); err != nil {
				log.Error(ctx, err, "cannot say that a visitor writes")
			}
		} else {
			p.Clear(ctx, ch.tenant, on, writing)
		}
	}
	args := map[string]any{}
	if m.Email != "" && last.Email == "" {
		args["email"] = m.Email
		if m.Name != "" {
			args["name"] = m.Name
		}
	}
	on := last.ID
	if m.Seen != "" {
		r, _, err := data.Get(as(ctx, ch.tenant), d.Records, entityEntry, m.Seen)
		if err != nil {
			s.trouble(c, err, "a reply could not be read")
			return
		}
		var e entry
		if r != nil && into(r, &e) && e.Kind == "reply" {
			for _, t := range had {
				if t.ID == e.Ticket && moment(e.At).After(moment(t.SeenAt)) {
					if t.ID != last.ID && len(args) > 0 {
						// the address is for the last, this for one before it
						send(ctx, d, ch, "ticket.visitor", t.ID, map[string]any{"seenAt": e.At})
						break
					}
					on, args["seenAt"] = t.ID, e.At
				}
			}
		}
	}
	if len(args) > 0 {
		if r := send(ctx, d, ch, "ticket.visitor", on, args); r.Common.Code >= 300 {
			s.trouble(c, errors.New(r.Common.Message), "what a visitor did was refused")
			return
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
