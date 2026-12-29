package apptools

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// What the tools that change definitions in batches share: forge.apply for
// an app, and game.apply for a game (forge 393i). app is the name the
// thing's ops and branches are kept under.

// notDrafts are the definition projections no reading of an app needs: the
// operation log and the deleted graphs. A tenant's first reading of either
// folds its whole history, so waiting for them had the first change built
// in a tenant wait many seconds on a slow computer (forge 97h-1). What
// reads the log settles it itself.
var notDrafts = []string{ops.Projector, drafts.TrashProjector}

// Settle waits until every projection of the definitions themselves has
// folded the stream, so what was just committed reads back.
func Settle(args features.ServiceArgs, store ops.Store) error {
	for _, pr := range live.Projectors.All(store.Registry()) {
		if pr.Area == live.AreaDefinitions && !slices.Contains(notDrafts, pr.ID) {
			if err := store.Settle(args.Context(), args.Principal.TenantID, pr.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Since are the ops on app after a sequence that are not of request, oldest
// first.
func Since(args features.ServiceArgs, store ops.Store, subs *subscribe.Subscriptions, app, branch string, after uint64, request string) ([]Change, error) {
	if err := Settle(args, store); err != nil {
		return nil, err
	}
	if err := store.Settle(args.Context(), args.Principal.TenantID, ops.Projector); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(map[string]any{"app": app, "after": after, "branch": cmp.Or(branch, live.Main)})
	data, _, fail := subs.Once(args, "ops.list", raw)
	if fail != nil {
		return nil, fmt.Errorf("%s", fail.Message)
	}
	b, _ := json.Marshal(data)
	var l ops.Log
	_ = json.Unmarshal(b, &l)
	out := []Change{}
	for _, r := range l.Requests {
		if r.ID == request {
			continue
		}
		for _, e := range r.Ops {
			out = append(out, Change{Seq: e.Seq, Request: e.Request, Command: e.Command, Target: e.TargetType + ":" + e.Target, Summary: e.Summary,
				Principal: fmt.Sprint(e.Principal), Actor: e.Actor, You: e.Principal == args.Principal.UserID})
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return cmp.Compare(a.Seq, b.Seq) })
	return out, nil
}

// Refused is what a tool gives of a batch that was refused: which op, why,
// and how to mend it.
func Refused(t bus.TransactResult, batch []live.Op) (tools.Result, error) {
	if len(t.Problems) == 0 {
		return tools.Result{}, fmt.Errorf("%s", t.Common.Message)
	}
	p := t.Problems[0]
	what := "the batch"
	var i int
	if _, err := fmt.Sscanf(p.Path, "ops.%d", &i); err == nil && i < len(batch) {
		what = fmt.Sprintf("ops.%d (%s, the op at index %d)", i, batch[i].Command, i)
	}
	msg := fmt.Sprintf("%s was refused: %s. Nothing was committed", what, p.Message)
	if p.Fix != "" {
		msg += "; fix: " + p.Fix
	}
	return tools.Result{Content: map[string]any{"status": "refused", "committed": false, "problems": t.Problems}}, fmt.Errorf("%s", msg)
}

// LastOfChat is the last request a chat made for the caller on app's
// branch that is not undone yet, "" when there is none.
func LastOfChat(args features.ServiceArgs, store ops.Store, subs *subscribe.Subscriptions, app, branch string) (string, error) {
	if err := Settle(args, store); err != nil {
		return "", err
	}
	if err := store.Settle(args.Context(), args.Principal.TenantID, ops.Projector); err != nil {
		return "", err
	}
	scope := "app:" + app
	if b := branchName(branch); b != "" {
		scope += "@" + b
	}
	raw, _ := json.Marshal(map[string]any{"scope": scope})
	data, _, fail := subs.Once(args, "ops.stack", raw)
	if fail != nil {
		return "", fmt.Errorf("%s", fail.Message)
	}
	b, _ := json.Marshal(data)
	var s ops.Stack
	_ = json.Unmarshal(b, &s)
	if i := slices.IndexFunc(s.Undo, func(it ops.StackItem) bool { return ByChat(args.Principal, it.Actor) }); i >= 0 {
		return s.Undo[i].Request, nil
	}
	return "", nil
}

// ByChat tells whether a request's actor is the chat, for the person who
// asks, or for an agent that asks (forge 393i-3) an agent working for the
// same person: what either may take back without being asked again.
func ByChat(p features.Principal, actor string) bool {
	if p.Kind == features.PrincipalAgent {
		return actor == "agent"
	}
	return actor == "chat"
}
