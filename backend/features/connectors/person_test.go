package connectors_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/jobs"
)

// An operation for a person to do themselves (forge 393f) is refused for
// anybody else, whatever they may do otherwise: an agent on somebody's
// behalf, an app, a service, a guest, a chat round, and a job that runs as
// the person.
func TestPersonOperations(t *testing.T) {
	f := setup(t, nil)
	connectors.ContributeBuiltins(f.reg, git.Source, []connectors.Contract{git.RepoContract(), git.ReviewContract()}, nil)
	const refusal = "for a person to do themselves"
	merge := connectors.Call{Contract: git.ReviewRef, Operation: "mergePullRequest", Connection: "c1", Args: json.RawMessage(`{"number":1,"expectHead":"abc"}`)}
	remove := connectors.Call{Contract: git.RepoRef, Operation: "deleteBranch", Connection: "c1", Args: json.RawMessage(`{"branch":"old","expectHead":"abc"}`)}
	read := connectors.Call{Contract: git.ReviewRef, Operation: "getPullRequest", Connection: "c1", Args: json.RawMessage(`{"number":1}`)}
	person := args()
	who := map[string]features.ServiceArgs{}
	for name, p := range map[string]features.Principal{
		"an agent":   features.AgentPrincipal(1, 9, 1),
		"an app":     features.AppPrincipal(1, "sites"),
		"a service":  features.ServicePrincipal(1),
		"nobody":     features.AnonymousPrincipal(),
		"a guest":    {Kind: features.PrincipalUser, TenantID: 1, UserID: 5, Guest: true},
		"a chat":     person.Principal,
		"a chat too": person.Principal,
		"a job":      person.Principal,
	} {
		a := args()
		a.Principal = p
		who[name] = a
	}
	round, chat, job := who["a chat"], who["a chat too"], who["a job"]
	round.Meta.RoundID, chat.Meta.ConversationID = 4, 3
	job.Ctx = jobs.WithInfo(job.Ctx, jobs.Info{ID: "job-1"})
	who["a chat"], who["a chat too"], who["a job"] = round, chat, job
	for name, a := range who {
		for _, c := range []connectors.Call{merge, remove} {
			if _, e := f.d.Call(a, c); e == nil || e.Code != connectors.CodeInvalid || !strings.Contains(e.Message, refusal) {
				t.Errorf("%s: %s gave %v", name, c.Operation, e)
			}
		}
		if _, e := f.d.Call(a, read); e == nil || strings.Contains(e.Message, refusal) {
			t.Errorf("%s may not even read: %v", name, e)
		}
	}
	for _, c := range []connectors.Call{merge, remove} { // past this check, there is no such connection
		if _, e := f.d.Call(person, c); e == nil || strings.Contains(e.Message, refusal) {
			t.Errorf("a person: %s gave %v", c.Operation, e)
		}
	}
}
