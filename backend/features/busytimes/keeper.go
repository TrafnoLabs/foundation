package busytimes

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

const (
	// Ahead is how far ahead a business sees when somebody is busy.
	Ahead = 183 * 24 * time.Hour

	lease     = 2 * time.Minute  // a process has a share this long at most
	again     = time.Minute      // until one that failed is tried again
	wait      = 10 * time.Minute // until one whose business has no Calendar for it is looked at again
	freshen   = time.Hour        // until every share is looked at again, whatever changed: days pass
	perCommit = 250
)

// errNotReady tells that the business has no Calendar that takes the times.
var errNotReady = errors.New("the business has no Calendar for this yet")

// Block is a time somebody is busy.
type Block struct {
	Start, End string // in UTC
	AllDay     bool
}

// Keeper is a process's part in keeping what businesses are shown in step.
type Keeper struct {
	Deps
	// FollowNew follows the changes committed from now on in a tenant
	// (project.Projections.FollowNew).
	FollowNew func(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, fn func(live.Event) error) error
	Now       func() time.Time // the clock; time.Now when nil
}

func (k *Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now().UTC()
	}
	return time.Now().UTC()
}

// Follow hears of what changes on the calendars of a personal tenant, once
// however often it is asked and however many processes do.
func (k *Keeper) Follow(ctx context.Context, from uint64) error {
	t := id(from)
	return k.FollowNew(ctx, from, "rec", "calendar.busy", "Notices that somebody's calendar changed, so that a business they chose sees when they are busy",
		[]string{"evt." + t + ".rec." + calendars + ".>", "evt." + t + ".rec." + occurrences + ".>"},
		// The follower outlives the call that started it
		func(live.Event) error { return k.changed(context.WithoutCancel(ctx), "from_id = ?", from) })
}

// changed counts a change on the shares that have none counted yet.
func (k *Keeper) changed(ctx context.Context, where string, args ...any) error {
	return k.DB.WithContext(ctx).Model(&identity.BusyShare{}).Where(where, args...).Where("changed <= seen").
		Update("changed", gorm.Expr("seen + 1")).Error
}

// Look follows the personal tenants that are shown from, and notices the
// shares that must begin or end because of who belongs where.
func (k *Keeper) Look(ctx context.Context) error {
	var rows []identity.BusyShare
	if err := k.DB.WithContext(ctx).Find(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	followed := map[uint64]bool{}
	for _, r := range rows {
		if !followed[r.FromID] && !tenancy.Closed(r.FromID) {
			followed[r.FromID] = true
			if err := k.Follow(ctx, r.FromID); err != nil {
				log.Warn(ctx, "following a calendar: %v", err)
			}
		}
	}
	allowed, err := k.allowed(ctx, 0)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if want := allowed[r.ID] && len(chosen(r)) > 0; want != (r.Shown != "") {
			if err := k.changed(ctx, "id = ?", r.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// allowed are the shares, or the one named, whose person belongs to both
// sides, a personal tenant that is open and a business.
func (k *Keeper) allowed(ctx context.Context, share uint64) (map[uint64]bool, error) {
	q := k.DB.WithContext(ctx).Table("busy_shares").Select("busy_shares.id, busy_shares.from_id").
		Joins("JOIN memberships mine ON mine.user_id = busy_shares.user_id AND mine.tenant_id = busy_shares.from_id AND mine.kind = ?", identity.KindMember).
		Joins("JOIN memberships theirs ON theirs.user_id = busy_shares.user_id AND theirs.tenant_id = busy_shares.tenant_id AND theirs.kind = ?", identity.KindMember).
		Joins("JOIN tenants f ON f.id = busy_shares.from_id AND f.kind = ?", identity.TenantPersonal).
		Joins("JOIN tenants b ON b.id = busy_shares.tenant_id AND b.kind <> ?", identity.TenantPersonal)
	if share != 0 {
		q = q.Where("busy_shares.id = ?", share)
	}
	var rows []struct{ ID, FromID uint64 }
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[uint64]bool{}
	for _, r := range rows {
		out[r.ID] = !tenancy.Closed(r.FromID)
	}
	return out, nil
}

// Sweep brings in step the shares that something changed for, and each one
// now and then. Any number of processes may run it.
func (k *Keeper) Sweep(ctx context.Context) error {
	now := k.now()
	var due []identity.BusyShare
	err := k.DB.WithContext(ctx).Where("lease_until IS NULL OR lease_until < ?", now).
		Where("changed > seen OR lease_until IS NOT NULL OR done_at IS NULL OR done_at < ?", now.Add(-freshen)).Order("id").Limit(50).Find(&due).Error
	if err != nil {
		return err
	}
	for _, row := range due {
		until := now.Add(lease)
		won := k.DB.WithContext(ctx).Model(&identity.BusyShare{}).Where("id = ? AND changed = ? AND (lease_until IS NULL OR lease_until < ?)", row.ID, row.Changed, now).
			Updates(map[string]any{"lease_until": until, "seen": row.Changed})
		if won.Error != nil {
			return won.Error
		}
		if won.RowsAffected == 0 {
			continue // another process has it, or it changed again
		}
		row.Seen = row.Changed
		work, cancel := context.WithTimeout(ctx, lease-10*time.Second)
		err := k.keep(work, &row)
		cancel()
		next := map[string]any{"lease_until": nil, "done_at": k.now()}
		switch {
		case ctx.Err() != nil:
			return nil // somebody else goes on once the lease is over
		case errors.Is(err, errNotReady):
			next = map[string]any{"lease_until": k.now().Add(wait)}
		case err != nil:
			// neither side is named: this line is nobody's but the server's
			log.Warn(ctx, "keeping the times somebody is busy: %v", err)
			next = map[string]any{"lease_until": k.now().Add(again)}
		}
		if err := k.DB.WithContext(ctx).Model(&identity.BusyShare{}).Where("id = ?", row.ID).Updates(next).Error; err != nil {
			return err
		}
	}
	return nil
}

// keep brings one share in step.
func (k *Keeper) keep(ctx context.Context, row *identity.BusyShare) error {
	var businesses, sides int64
	if err := k.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", row.TenantID).Count(&businesses).Error; err != nil {
		return err
	}
	if businesses == 0 {
		return k.drop(ctx, row) // what it had went with it
	}
	if tenancy.Closed(row.TenantID) {
		return nil // nothing changes in it until it opens again
	}
	allowed, err := k.allowed(ctx, row.ID)
	if err != nil {
		return err
	}
	ids := chosen(*row)
	if allowed[row.ID] && len(ids) > 0 {
		blocks, left, err := k.busy(ctx, row.UserID, row.FromID, ids)
		if err != nil {
			return err
		}
		if left {
			return k.show(ctx, row, blocks)
		}
		ids = nil // every calendar chosen is gone
	}
	if err := k.takeBack(ctx, row); err != nil {
		return err
	}
	if err := k.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", row.FromID).Count(&sides).Error; err != nil {
		return err
	}
	// A personal tenant that is closed may come back, and with it this. One
	// the person left does not: they would choose again.
	if closed := sides > 0 && tenancy.Closed(row.FromID); len(ids) == 0 || !closed {
		return k.drop(ctx, row)
	}
	return nil
}

// drop forgets a share, unless it was chosen again meanwhile.
func (k *Keeper) drop(ctx context.Context, row *identity.BusyShare) error {
	return k.DB.WithContext(ctx).Where("id = ? AND calendars = ? AND shown = ''", row.ID, row.Calendars).Delete(&identity.BusyShare{}).Error
}

// busy is when the person is busy by the calendars they chose, read as
// themselves; left tells whether any of those calendars is still there.
func (k *Keeper) busy(ctx context.Context, user, from uint64, ids []string) (blocks []Block, left bool, err error) {
	if err := k.Records.Projections.Settle(ctx, from, data.Projector); err != nil {
		return nil, false, err
	}
	have, err := k.calendarsOf(ctx, user, from)
	if err != nil {
		return nil, false, err
	}
	have = slices.DeleteFunc(have, func(c Calendar) bool { return !slices.Contains(ids, c.ID) })
	if len(have) == 0 {
		return nil, false, nil
	}
	ids = ids[:0:0]
	for _, c := range have {
		ids = append(ids, c.ID)
	}
	today := k.now().Truncate(24 * time.Hour)
	in, _ := json.Marshal(ids)
	first, _ := json.Marshal(today.AddDate(0, 0, -1).Format(time.RFC3339))
	last, _ := json.Marshal(today.Add(Ahead).Format(time.RFC3339))
	r, err := data.Find(person(ctx, user, from), k.Records, data.Query{Entity: occurrences, Fields: []string{"start", "end", "allDay", "status", "transparency"},
		Filter: &data.Filter{And: []data.Filter{{Field: "calendar", Op: "in", Value: in}, {Field: "start", Op: "lt", Value: last}, {Field: "end", Op: "gt", Value: first}}}})
	if err != nil {
		return nil, false, err
	}
	for _, o := range r.Records {
		if text(o["status"]) == "cancelled" || text(o["transparency"]) == "transparent" {
			continue
		}
		blocks = append(blocks, Block{Start: text(o["start"]), End: text(o["end"]), AllDay: yes(o["allDay"])})
	}
	return Join(blocks), true, nil
}

// Join joins times that overlap or meet, so that what is shown tells neither
// how many things somebody has nor where one ends and the next begins. Whole
// days are joined with whole days alone.
func Join(blocks []Block) []Block {
	at := func(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
	blocks = slices.DeleteFunc(slices.Clone(blocks), func(b Block) bool { return !at(b.End).After(at(b.Start)) })
	slices.SortFunc(blocks, func(a, b Block) int {
		if a.AllDay != b.AllDay {
			if a.AllDay {
				return -1
			}
			return 1
		}
		return cmp.Or(at(a.Start).Compare(at(b.Start)), at(a.End).Compare(at(b.End)))
	})
	out := []Block{}
	for _, b := range blocks {
		if n := len(out); n > 0 && out[n-1].AllDay == b.AllDay && !at(b.Start).After(at(out[n-1].End)) {
			if at(b.End).After(at(out[n-1].End)) {
				out[n-1].End = b.End
			}
			continue
		}
		out = append(out, b)
	}
	return out
}

// show makes the calendar in the business hold just these times.
func (k *Keeper) show(ctx context.Context, row *identity.BusyShare, blocks []Block) error {
	as := service(ctx, row.TenantID)
	if err := k.Records.Projections.Settle(ctx, row.TenantID, data.Projector); err != nil {
		return err
	}
	if row.Shown != "" {
		cal, _, err := data.Get(as, k.Records, calendars, row.Shown)
		if err != nil {
			return err
		}
		if cal == nil { // it was not made, or somebody removed it
			if err := k.takeBack(ctx, row); err != nil {
				return err
			}
		}
	}
	if row.Shown == "" {
		if problem, err := k.problem(ctx, row.TenantID); err != nil || problem != "" {
			return cmp.Or(err, errNotReady)
		}
		// written down before it is made, so that it is never forgotten
		if err := k.shown(ctx, row, Prefix+id(features.NewTSID())); err != nil {
			return err
		}
		if err := k.send(as, []live.Op{create(row.Shown, calendars, map[string]any{"name": "Busy", "owner": id(row.UserID), "kind": Kind, "readOnly": true})}); err != nil {
			return err
		}
	}
	has, err := k.times(ctx, row)
	if err != nil {
		return err
	}
	want := map[Block]bool{}
	for _, b := range blocks {
		want[b] = true
	}
	ops := []live.Op{}
	for _, o := range has {
		if b := (Block{Start: text(o["start"]), End: text(o["end"]), AllDay: yes(o["allDay"])}); want[b] {
			delete(want, b)
			continue
		}
		ops = append(ops, remove(text(o[data.MetaID]), occurrences))
	}
	for _, b := range blocks {
		if want[b] {
			// The event it names is none: there is nothing behind a time
			ops = append(ops, create(id(features.NewTSID()), occurrences, map[string]any{"calendar": row.Shown, "event": row.Shown, "start": b.Start, "end": b.End, "allDay": b.AllDay}))
		}
	}
	return k.send(as, ops)
}

// takeBack removes the times from the business, and then their calendar.
func (k *Keeper) takeBack(ctx context.Context, row *identity.BusyShare) error {
	if row.Shown == "" {
		return nil
	}
	as := service(ctx, row.TenantID)
	if err := k.Records.Projections.Settle(ctx, row.TenantID, data.Projector); err != nil {
		return err
	}
	has, err := k.times(ctx, row)
	if err != nil {
		return err
	}
	ops := []live.Op{}
	for _, o := range has {
		ops = append(ops, remove(text(o[data.MetaID]), occurrences))
	}
	cal, _, err := data.Get(as, k.Records, calendars, row.Shown)
	if err != nil {
		return err
	}
	if cal != nil {
		ops = append(ops, remove(row.Shown, calendars))
	}
	if err := k.send(as, ops); err != nil {
		return err
	}
	return k.shown(ctx, row, "")
}

func (k *Keeper) shown(ctx context.Context, row *identity.BusyShare, calendar string) error {
	row.Shown = calendar
	return k.DB.WithContext(ctx).Model(&identity.BusyShare{}).Where("id = ?", row.ID).Update("shown", calendar).Error
}

// times are what the business is shown now.
func (k *Keeper) times(ctx context.Context, row *identity.BusyShare) ([]data.Record, error) {
	cal, _ := json.Marshal(row.Shown)
	r, err := data.Find(service(ctx, row.TenantID), k.Records, data.Query{Entity: occurrences, Where: map[string]json.RawMessage{"calendar": cal}, Sort: []data.Sort{{Field: "start"}}})
	return r.Records, err
}

func create(target, entity string, values map[string]any) live.Op {
	raw, _ := json.Marshal(map[string]any{"entity": entity, "values": values})
	return live.Op{Command: "record.create", Target: target, Args: raw}
}

func remove(target, entity string) live.Op {
	raw, _ := json.Marshal(map[string]any{"entity": entity})
	return live.Op{Command: "record.delete", Target: target, Args: raw}
}

func (k *Keeper) send(as features.ServiceArgs, ops []live.Op) error {
	for some := range slices.Chunk(ops, perCommit) {
		res := k.Records.Bus.Transact(bus.Request{ServiceArgs: as, ID: source + "-" + id(features.NewTSID()), App: calendarApp}, some, false)
		if res.Common.Code != http.StatusOK {
			return errors.New(res.Common.Message)
		}
	}
	return nil
}
