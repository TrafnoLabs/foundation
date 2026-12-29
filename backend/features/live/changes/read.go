package changes

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/nats-io/nats.go/jetstream"
)

// Error codes of reading a change.
const (
	CodeHelping = "helping"           // the caller is in the tenant only to help
	CodeNotKept = "commands_not_kept" // applied before commands were kept
)

// sent are an applied change's commands as the tenant's KV holds them
// beside its record, under <userId>.<preview>.ops, compressed; By is, for
// each of the commit's events, the index of the command that decided it.
type sent struct {
	Ops []live.Op `json:"ops"`
	By  []int     `json:"by"`
}

// keepSent keeps a change's commands. One that takes another back has none
// of its own: they hold the old values.
func (d Deps) keepSent(args features.ServiceArgs, id string, k kept) error {
	if k.TakesBack != "" {
		return nil
	}
	s := sent{Ops: k.Ops}
	for _, e := range k.Events {
		s.By = append(s.By, e.Op)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, _ = z.Write(raw)
	if err := z.Close(); err != nil {
		return err
	}
	kv, err := d.made(args.Context(), args.Principal.TenantID)
	if err != nil {
		return err
	}
	_, err = kv.Put(args.Context(), key(args, id)+".ops", buf.Bytes())
	return err
}

func (d Deps) sent(args features.ServiceArgs, id string) (s sent, ok bool, err error) {
	kv, err := d.made(args.Context(), args.Principal.TenantID)
	if err != nil {
		return s, false, err
	}
	e, err := kv.Get(args.Context(), key(args, id)+".ops")
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	z, err := gzip.NewReader(bytes.NewReader(e.Value()))
	if err != nil {
		return s, false, err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return s, false, err
	}
	return s, true, json.Unmarshal(raw, &s)
}

// ReadArgs are change.read's.
type ReadArgs struct {
	Request string `json:"request"`
}

// Detail is an applied change with the commands it was made of.
type Detail struct {
	Change
	Tenant   string `json:"tenant"`
	TenantID uint64 `json:"tenantId,string"`
	// Changes is definitions, records or an app's own data.
	Changes string `json:"changes"`
	// Commands are the commands in order, their targets named; none for a
	// change that takes another back.
	Commands []SentCommand `json:"commands,omitempty"`
}

// SentCommand is a command of an applied change and what it touched.
type SentCommand struct {
	Command
	Touched []Touched `json:"touched,omitempty"`
}

// Touched is one thing a command made, changed or deleted, by id only.
type Touched struct {
	Type  string `json:"type"` // the entity type, or graph, prefab, app…
	ID    string `json:"id"`
	Event string `json:"event"` // the first event it had: created, updated, deleted…
}

// Read gives a change of the caller's with its commands, for keeping it
// outside Axiom (forge 77c-1). Someone who is in the tenant only to help
// takes nothing out of it.
func Read(args features.ServiceArgs, deps Deps, a ReadArgs) (Detail, *features.ServiceResponse) {
	if fail := barred(args); fail != nil {
		return Detail{}, fail
	}
	if authz.Helping(args.Principal) {
		return Detail{}, args.Fail(http.StatusForbidden, log.Code(CodeHelping).New("this account is in this tenant to help, so what it changed here is the tenant's and is not taken out of it"))
	}
	broken := func(err error) (Detail, *features.ServiceResponse) {
		return Detail{}, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read the change"))
	}
	all, err := deps.applied(args)
	if err != nil {
		return broken(err)
	}
	i := slices.IndexFunc(all, func(r record) bool { return r.Request == a.Request })
	if i < 0 {
		return Detail{}, args.Fail(http.StatusNotFound, log.Code(CodeUnknown).New("this account applied no such change in this tenant in the last 30 days; change.list lists them"))
	}
	r := all[i]
	if fail := noteChange(args, deps, r); fail != nil {
		return Detail{}, fail
	}
	out := Detail{Tenant: deps.tenant(args), TenantID: args.Principal.TenantID, Changes: deps.areaName(r.Mark.Area),
		Change: Change{Request: r.Request, Title: r.Title, Summary: r.Summary, At: r.At.Truncate(time.Second), TakesBack: r.Undoes, TakenBackBy: takenBy(all)[r.Request]}}
	if r.Undoes != "" {
		return out, nil
	}
	s, ok, err := deps.sent(args, strings.TrimPrefix(r.Request, "chg-"))
	if err != nil {
		return broken(err)
	}
	if !ok {
		return Detail{}, args.Fail(http.StatusConflict, log.Code(CodeNotKept).New("the commands of this change were not kept, since it was applied before Axiom kept them"))
	}
	for _, o := range s.Ops {
		out.Commands = append(out.Commands, SentCommand{Command: Command{Command: o.Command, Target: o.Target, Args: o.Args}})
	}
	events, err := deps.Bus.Commit(args.Context(), args.Principal.TenantID, r.Mark.Area, r.Seq)
	if err != nil {
		return broken(err)
	}
	if len(events) != len(s.By) {
		return broken(log.Errorf("%s has %d events, not %d", r.Request, len(events), len(s.By)))
	}
	for i, e := range events {
		if e.RequestID != r.Request || s.By[i] < 0 || s.By[i] >= len(out.Commands) {
			return broken(log.Errorf("the events at %d are not of %s", r.Seq, r.Request))
		}
		if strings.HasPrefix(e.Target.Type, "_") {
			continue // a counter
		}
		c := &out.Commands[s.By[i]]
		if !slices.ContainsFunc(c.Touched, func(t Touched) bool { return t.Type == e.Target.Type && t.ID == e.Target.ID }) {
			c.Touched = append(c.Touched, Touched{Type: e.Target.Type, ID: e.Target.ID, Event: e.Type})
		}
	}
	return out, nil
}
