package chroniclesource_test

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

// An agent's run searches the memory of MemoryOf alone (forge 15a): that
// person's entries and the tenant's shared ones, never the global
// tenant's; without MemoryOf, none. A person still searches their own and
// the global ones.
func TestAgentMemory(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(retrieval.Sources)
	stores := retrievaltest.Contribute(reg, t.TempDir())
	ctx := context.Background()
	for _, r := range []chronicle.Row{
		{EntryID: 1, TenantID: 1, OwnerID: 2, Title: "Ana's refund note", Text: "refund customers within ten days"},
		{EntryID: 2, TenantID: 1, OwnerID: 3, Title: "Bo's refund note", Text: "refund policy Bo keeps private"},
		{EntryID: 3, TenantID: 1, OwnerID: 4, Shared: true, Title: "Team refund note", Text: "refund requests go to billing"},
		{EntryID: 4, TenantID: features.GlobalTenantID, OwnerID: 9, Shared: true, Title: "Platform refund note", Text: "refund notes shared with everyone"},
	} {
		stores.Memory.Put(ctx, r)
	}
	service := retrievaltest.Service(reg, nil)
	found := func(p features.Principal) []string {
		t.Helper()
		resp := service.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: p}, Query: "refund", Sources: []string{"chronicle"}, LexicalSemantic: -5, TopK: 10})
		if resp.Common.Code >= 300 {
			t.Fatal(resp.Common.Message)
		}
		var out []string
		for _, s := range resp.Segments {
			out = append(out, s.Key)
		}
		slices.Sort(out)
		return out
	}
	forAna := features.AgentPrincipal(1, 50, 2)
	forAna.MemoryOf = 2
	if got := found(forAna); !slices.Equal(got, []string{"1", "3"}) {
		t.Errorf("an agent with Ana's memory found %v, want Ana's own and the tenant's shared", got)
	}
	if got := found(features.AgentPrincipal(1, 50, 2)); len(got) != 0 {
		t.Errorf("an agent with no memory owner found %v", got)
	}
	if got := found(features.AppPrincipal(1, "mail")); len(got) != 0 {
		t.Errorf("an app found %v", got)
	}
	if got := found(features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}); !slices.Equal(got, []string{"1", "3", "4"}) {
		t.Errorf("Ana found %v, want her own, the tenant's and the global shared ones", got)
	}
}

// A project's entries (forge 35f-6) are found by its readers, by their
// facts too ("Home: Greyhaven"), and by nobody else.
func TestProjectMemory(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(retrieval.Sources)
	stores := retrievaltest.Contribute(reg, t.TempDir())
	ctx := context.Background()
	stores.Memory.Put(ctx, chronicle.Row{EntryID: 1, TenantID: 1, OwnerID: 2, Scope: "project:bible", Title: "Corwin", Text: "# Corwin\n\nHome: Greyhaven\nStatus: Alive"})
	stores.Memory.Put(ctx, chronicle.Row{EntryID: 2, TenantID: 1, OwnerID: 2, Scope: "project:other", Title: "Tarn", Text: "# Tarn\n\nHome: Greyhaven"})
	chronicle.SetProjectAccess(func(_ context.Context, p features.Principal) []chronicle.ProjectGrant {
		if p.UserID == 3 {
			return []chronicle.ProjectGrant{{Scope: "project:bible"}}
		}
		return nil
	})
	defer chronicle.SetProjectAccess(nil)
	service := retrievaltest.Service(reg, nil)
	found := func(user uint64) []string {
		t.Helper()
		resp := service.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}},
			Query: "Greyhaven", Sources: []string{"chronicle"}, LexicalSemantic: -5, TopK: 10})
		var out []string
		for _, s := range resp.Segments {
			out = append(out, s.Key)
		}
		slices.Sort(out)
		return out
	}
	if got := found(3); !slices.Equal(got, []string{"1"}) {
		t.Errorf("a reader of the project found %v", got)
	}
	if got := found(4); len(got) != 0 {
		t.Errorf("someone else found %v", got)
	}
	if got := found(2); len(got) != 0 {
		t.Errorf("who made the entries, but reads the project no more, found %v", got)
	}
}

// What is switched off in the workspace a search is made in (forge 16e) is
// not found there, for an agent working for its person neither; when that
// cannot be told, nothing is.
func TestSwitchedOffMemory(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(retrieval.Sources)
	stores := retrievaltest.Contribute(reg, t.TempDir())
	ctx := context.Background()
	for _, r := range []chronicle.Row{
		{EntryID: 1, TenantID: 1, OwnerID: 2, Title: "Refunds", Text: "refund within ten days"},
		{EntryID: 2, TenantID: 1, OwnerID: 2, Title: "Refunds in May", Text: "refund within a month"},
		{EntryID: 4, TenantID: features.GlobalTenantID, OwnerID: 9, Shared: true, Title: "Everyone's", Text: "refund notes"},
	} {
		stores.Memory.Put(ctx, r)
	}
	var failed error
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		if args.Meta.Workspace.ID == "spring" {
			return map[uint64]bool{1: true, 4: true}, failed
		}
		return nil, failed
	})
	defer chronicle.SetSwitched(nil)
	service := retrievaltest.Service(reg, nil)
	found := func(p features.Principal, workspace string) []string {
		resp := service.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: p, Meta: features.Meta{Workspace: features.WorkspaceRef{UserID: 2, ID: workspace}}},
			Query: "refund", Sources: []string{"chronicle"}, LexicalSemantic: -5, TopK: 10})
		var out []string
		for _, s := range resp.Segments {
			out = append(out, s.Key)
		}
		slices.Sort(out)
		return out
	}
	ana := features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}
	agent := features.AgentPrincipal(1, 50, 2)
	agent.MemoryOf = 2
	if got := found(ana, "spring"); !slices.Equal(got, []string{"2"}) {
		t.Errorf("in the workspace: %v", got)
	}
	if got := found(agent, "spring"); !slices.Equal(got, []string{"2"}) {
		t.Errorf("an agent there: %v", got)
	}
	if got := found(ana, "other"); !slices.Equal(got, []string{"1", "2", "4"}) {
		t.Errorf("in another: %v", got)
	}
	failed = context.DeadlineExceeded
	if got := found(ana, "spring"); len(got) != 0 {
		t.Errorf("when it cannot be told: %v", got)
	}
}
