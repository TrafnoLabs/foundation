package mailmove

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
)

// At most this many records, or about this much of them, in one commit.
const (
	batchRecords = 50
	batchBytes   = 2 << 20
	pageSize     = 200
)

func now() time.Time { return time.Now().UTC() }

func text(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

func yes(r data.Record, field string) bool {
	var b bool
	_ = json.Unmarshal(r[field], &b)
	return b
}

func at(r data.Record, field string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, text(r, field))
	return t
}

// publicOf is an error's text for a person, when it has the code.
func publicOf(err error, code string) (string, bool) {
	o, ok := oops.AsOops(err)
	if !ok || o.Code() != any(code) {
		return "", false
	}
	return o.Public(), true
}

// ownTypes are the Mail app's entity types whose records are an account's:
// those with a relation account to it. They are found rather than named, so
// a type added to Mail moves too.
func (d Deps) ownTypes(ctx context.Context, tenant uint64) ([]records.EntityType, error) {
	types, err := data.PublishedTypes(ctx, d.Records, tenant)
	if err != nil {
		return nil, err
	}
	var out []records.EntityType
	for _, e := range types {
		if e.Owner != "app:"+App {
			continue
		}
		if slices.ContainsFunc(e.Visible(), func(f records.Field) bool {
			return f.ID == accountField && f.Relation != nil && f.Relation.Entity == accountType
		}) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b records.EntityType) int {
		if a.ID == stateType { // found through their threads, so gone first
			return -1
		}
		if b.ID == stateType {
			return 1
		}
		return 0
	})
	return out, nil
}

// moving are the types that go along. What agents did with the account's
// mail stays out: the agents are the tenant's it leaves.
func moving(types []records.EntityType) []records.EntityType {
	return slices.DeleteFunc(slices.Clone(types), func(e records.EntityType) bool { return e.ID == runType })
}

// missing names a field the other tenant's Mail does not have, empty when
// it has them all.
func (d Deps) missing(ctx context.Context, from, to uint64) (string, error) {
	types, err := d.ownTypes(ctx, from)
	if err != nil {
		return "", err
	}
	account, problems := data.Entity(server(ctx, from), d.Records.Projections, accountType)
	if problems != nil {
		return accountType, nil
	}
	for _, e := range append(moving(types), account) {
		there, problems := data.Entity(server(ctx, to), d.Records.Projections, e.ID)
		if problems != nil {
			return e.ID, nil
		}
		for _, f := range e.Visible() {
			if !slices.ContainsFunc(there.Visible(), func(g records.Field) bool { return g.ID == f.ID && g.Type == f.Type }) {
				return e.ID + "." + f.ID, nil
			}
		}
	}
	return "", nil
}

// count is how many records of a type an account has.
func (d Deps) count(ctx context.Context, tenant uint64, typ, account string) (int, error) {
	e, problems := data.Entity(server(ctx, tenant), d.Records.Projections, typ)
	if problems != nil {
		return 0, nil
	}
	if !e.SQL() {
		recs, err := d.ofAccount(ctx, tenant, typ, account)
		return len(recs), err
	}
	res, err := data.Summarize(server(ctx, tenant), d.Records, data.Aggregation{Entity: typ, Where: where(accountField, account),
		Aggregates: []data.Aggregate{{Op: "count", As: "n"}}})
	if err != nil || len(res.Groups) == 0 {
		return 0, err
	}
	var n int
	err = json.Unmarshal(res.Groups[0].Values["n"], &n)
	return n, err
}

func where(field, value string) map[string]json.RawMessage {
	raw, _ := json.Marshal(value)
	return map[string]json.RawMessage{field: raw}
}

// ofAccount are a small type's records of an account.
func (d Deps) ofAccount(ctx context.Context, tenant uint64, typ, account string) ([]data.Record, error) {
	recs, err := data.RecordsOf(d.Records, tenant, typ)
	if err != nil {
		return nil, log.Wrap(err)
	}
	return slices.DeleteFunc(recs, func(r data.Record) bool { return text(r, accountField) != account }), ctx.Err()
}

// each gives fn an account's records of a type, a page at a time. Records
// kept in a table are read from it, which holds what was committed before.
func (d Deps) each(ctx context.Context, tenant uint64, e records.EntityType, account string, since time.Time, fn func([]data.Record) error) error {
	args := server(ctx, tenant)
	if !e.SQL() {
		if err := d.Records.Projections.Settle(ctx, tenant, data.Projector); err != nil {
			return log.Wrap(err)
		}
		recs, err := d.ofAccount(ctx, tenant, e.ID, account)
		if err != nil {
			return err
		}
		recs = slices.DeleteFunc(recs, func(r data.Record) bool { return at(r, data.MetaUpdatedAt).Before(since) })
		for page := range slices.Chunk(recs, pageSize) {
			if err := fn(page); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	pages := func(q data.Query, keep func(data.Record) (bool, error)) error {
		q.Entity, q.Limit = e.ID, pageSize
		if !since.IsZero() {
			raw, _ := json.Marshal(since.Format(time.RFC3339Nano))
			q.Filter = &data.Filter{Field: data.MetaUpdatedAt, Op: "gte", Value: raw}
		}
		for {
			res, err := data.Find(args, d.Records, q)
			if err != nil {
				return log.Wrap(err)
			}
			page := res.Records
			if keep != nil {
				page = nil
				for _, r := range res.Records {
					ok, err := keep(r)
					if err != nil {
						return err
					}
					if ok {
						page = append(page, r)
					}
				}
			}
			if len(page) > 0 {
				if err := fn(page); err != nil {
					return err
				}
			}
			if res.Next == "" {
				return ctx.Err()
			}
			q.Cursor = res.Next
		}
	}
	if err := pages(data.Query{Where: where(accountField, account)}, nil); err != nil || e.ID != stateType {
		return err
	}
	// Older ones do not name their account, only their thread
	return pages(data.Query{Where: map[string]json.RawMessage{accountField: json.RawMessage("null")}}, func(r data.Record) (bool, error) {
		t, _, err := data.Get(args, d.Records, threadType, text(r, "thread"))
		return t != nil && text(t, accountField) == account, err
	})
}

// carried is a record as it is in the other tenant, nil when it stays: its
// own values, but for what only means something here. Those are other
// people, the agents, and what belongs to other apps.
func carried(e records.EntityType, r data.Record, m Move) map[string]json.RawMessage {
	me := strconv.FormatUint(m.User, 10)
	if e.ID == stateType && text(r, "user") != me {
		return nil
	}
	out := map[string]json.RawMessage{}
	for _, f := range e.Visible() {
		v := r[f.ID]
		if records.IsNull(v) || records.IsComputed(f) {
			continue
		}
		if f.Relation != nil && f.Relation.Entity == "user" {
			if v = only(v, me); v == nil {
				continue
			}
		}
		out[f.ID] = v
	}
	drop := func(fields ...string) {
		for _, f := range fields {
			delete(out, f)
		}
	}
	switch e.ID {
	case threadType:
		if v := only(out["unreadBy"], me); v != nil {
			out["unreadBy"] = v
		} else {
			drop("unreadBy")
		}
	case stateType:
		raw, _ := json.Marshal(m.Account)
		out[accountField] = raw
	case draftType:
		drop("agent", "agentRun", "agentBody", "cited", "citations")
	case letterType:
		drop("group")
	case letterToType:
		drop("contact")
	}
	return out
}

// account is the account itself as it is in the other tenant: the person's
// own.
func carriedAccount(e records.EntityType, r data.Record, m Move) map[string]json.RawMessage {
	out := carried(e, r, m)
	for _, f := range []string{"members", "primaryOwner", "support", "supportTeam", "supportSince", "receiptsFolder", "receiptsSince"} {
		delete(out, f)
	}
	out["owner"], _ = json.Marshal(strconv.FormatUint(m.User, 10))
	out["kind"] = json.RawMessage(`"personal"`)
	return out
}

// only is a user, or a list of them, without anybody but me; nil when
// nobody is left.
func only(v json.RawMessage, me string) json.RawMessage {
	var one string
	if json.Unmarshal(v, &one) == nil {
		if one == me {
			return v
		}
		return nil
	}
	var many []string
	if json.Unmarshal(v, &many) != nil || !slices.Contains(many, me) {
		return nil
	}
	raw, _ := json.Marshal([]string{me})
	return raw
}

// filesIn finds every file a value refers to, however deep.
func filesIn(raw json.RawMessage, found func(id string)) {
	if len(raw) == 0 || raw[0] != '{' && raw[0] != '[' {
		return
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		walkFiles(v, found)
	}
}

func walkFiles(v any, found func(id string)) {
	switch x := v.(type) {
	case []any:
		for _, i := range x {
			walkFiles(i, found)
		}
	case map[string]any:
		id, _ := x["id"].(string)
		_, named := x["name"].(string)
		_, sized := x["size"].(float64)
		if id != "" && named && sized {
			found(id)
		}
		for _, i := range x {
			walkFiles(i, found)
		}
	}
}

// bring copies the files a record refers to, and leaves out of its values
// a file that is gone here, which the other tenant would refuse.
func (w *work) bring(e records.EntityType, values map[string]json.RawMessage) error {
	gone := map[string]bool{}
	for _, v := range values {
		var err error
		filesIn(v, func(id string) {
			if err != nil || w.files[id] || gone[id] {
				return
			}
			var ok bool
			if ok, err = w.copier.CopyTo(w.ctx, w.m.From, w.m.To, id); err == nil {
				if ok {
					w.files[id] = true
				} else {
					gone[id] = true
				}
			}
		})
		if err != nil {
			return log.Wrap(err)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	for _, f := range e.Visible() {
		refs := records.FilesOf(f, values[f.ID])
		kept := slices.DeleteFunc(slices.Clone(refs), func(r records.FileRef) bool { return gone[r.ID] })
		switch {
		case len(kept) == len(refs):
		case f.Type == "file" || len(kept) == 0:
			delete(values, f.ID)
		default:
			values[f.ID], _ = json.Marshal(kept)
		}
	}
	return nil
}

// batch gathers changes to records of one tenant and commits them
// together. They are the server's, marked so that no app acts on them.
type batch struct {
	w      *work
	tenant uint64
	ops    []live.Op
	size   int
	n      int
}

func (b *batch) add(command, target string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return log.Wrap(err)
	}
	if len(b.ops) > 0 && b.size+len(raw) > batchBytes {
		if err := b.flush(); err != nil {
			return err
		}
	}
	b.ops, b.size, b.n = append(b.ops, live.Op{Command: command, Target: target, Args: raw}), b.size+len(raw), b.n+1
	if len(b.ops) >= batchRecords {
		return b.flush()
	}
	return nil
}

func (b *batch) flush() error {
	if len(b.ops) == 0 {
		return b.w.ctx.Err()
	}
	if err := b.w.check(); err != nil {
		return err
	}
	res := b.w.d.Records.Bus.Transact(bus.Request{ServiceArgs: server(b.w.ctx, b.tenant), ID: "move-" + strconv.FormatUint(features.NewTSID(), 10), Actor: live.ActorMove}, b.ops, false)
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		if len(res.Problems) > 0 {
			msg = res.Problems[0].Path + ": " + res.Problems[0].Message
		}
		return log.With("tenant", b.tenant).Errorf("%s of %d records was refused: %s", b.ops[0].Command, len(b.ops), msg)
	}
	b.ops, b.size = nil, 0
	return nil
}

// same tells whether two stored values are one, whatever their spelling.
func same(a, b json.RawMessage) bool {
	if records.IsNull(a) || records.IsNull(b) {
		return records.IsNull(a) == records.IsNull(b)
	}
	if string(a) == string(b) {
		return true
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// pass makes the records there what they are here, looking at those changed
// since only when it is given, and gives how many it had to change.
func (w *work) pass(since time.Time, progress func(n int) error) (int, error) {
	types, err := w.d.ownTypes(w.ctx, w.m.From)
	if err != nil {
		return 0, err
	}
	types = moving(types)
	there := server(w.ctx, w.m.To)
	if err := w.d.Records.Projections.Settle(w.ctx, w.m.To, data.Projector); err != nil {
		return 0, log.Wrap(err)
	}
	b := &batch{w: w, tenant: w.m.To}
	for _, e := range types {
		err := w.d.each(w.ctx, w.m.From, e, w.m.Account, since, func(page []data.Record) error {
			for _, r := range page {
				want := carried(e, r, w.m)
				if want == nil {
					continue
				}
				id := text(r, data.MetaID)
				if e.ID == threadType {
					if err := w.labels(want["labels"]); err != nil {
						return err
					}
				}
				if err := w.bring(e, want); err != nil {
					return err
				}
				have, _, err := data.Get(there, w.d.Records, e.ID, id)
				if err != nil {
					return err
				}
				if have == nil {
					if err := b.add("record.create", id, map[string]any{"entity": e.ID, "values": want}); err != nil {
						return err
					}
					continue
				}
				set := map[string]json.RawMessage{}
				for _, f := range e.Visible() {
					if !records.IsComputed(f) && !same(want[f.ID], have[f.ID]) {
						if set[f.ID] = want[f.ID]; set[f.ID] == nil {
							set[f.ID] = json.RawMessage("null")
						}
					}
				}
				if len(set) > 0 {
					if err := b.add("record.update", id, map[string]any{"entity": e.ID, "set": set}); err != nil {
						return err
					}
				}
			}
			return progress(len(page))
		})
		if err != nil {
			return b.n, err
		}
	}
	if err := b.flush(); err != nil || !since.IsZero() {
		return b.n, err
	}
	// What was deleted here meanwhile goes there too
	here := server(w.ctx, w.m.From)
	for _, e := range types {
		err := w.d.each(w.ctx, w.m.To, e, w.m.Account, time.Time{}, func(page []data.Record) error {
			for _, r := range page {
				id := text(r, data.MetaID)
				if have, _, err := data.Get(here, w.d.Records, e.ID, id); err != nil {
					return err
				} else if have != nil {
					continue
				}
				if err := b.add("record.delete", id, map[string]any{"entity": e.ID}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return b.n, err
		}
	}
	return b.n, b.flush()
}

// labels makes the labels a thread has that the other tenant lacks.
// Threads name them by their name.
func (w *work) labels(raw json.RawMessage) error {
	var names []string
	if json.Unmarshal(raw, &names) != nil || len(names) == 0 {
		return nil
	}
	if w.known == nil {
		recs, err := data.RecordsOf(w.d.Records, w.m.To, labelType)
		if err != nil {
			return log.Wrap(err)
		}
		w.known = map[string]bool{}
		for _, r := range recs {
			w.known[text(r, "name")] = true
		}
	}
	for _, name := range names {
		if w.known[name] {
			continue
		}
		recs, err := data.RecordsOf(w.d.Records, w.m.From, labelType)
		if err != nil {
			return log.Wrap(err)
		}
		i := slices.IndexFunc(recs, func(r data.Record) bool { return text(r, "name") == name })
		if i >= 0 {
			// Its id is written down first, so that putting back finds it
			id := strconv.FormatUint(features.NewTSID(), 10)
			if err := w.change(func(m *Move) { m.Labels = append(m.Labels, id) }); err != nil {
				return err
			}
			b := &batch{w: w, tenant: w.m.To}
			if err := b.add("record.create", id, map[string]any{"entity": labelType, "values": map[string]any{"name": name, "colour": recs[i]["colour"]}}); err != nil {
				return err
			}
			if err := b.flush(); err != nil {
				return err
			}
		}
		w.known[name] = true
	}
	return nil
}

// copierOf is the files store as one that copies between tenants.
func (d Deps) copierOf() (files.Copier, error) {
	c, ok := d.Records.Files.(files.Copier)
	if !ok {
		return nil, errors.New("files cannot be copied on this server")
	}
	return c, nil
}

// holdsFiles tells whether a field may refer to files.
func holdsFiles(f records.Field) bool {
	item, _ := records.ItemOf(f)
	return f.Type == "file" || item.Type == "file" || f.Type == "json" || f.Type == "richText"
}
