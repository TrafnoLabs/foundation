package authz

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// fakeAgents is a directory of agents for tests.
type fakeAgents map[uint64]AgentInfo

func (f fakeAgents) Agent(_ context.Context, tenant, id uint64) (AgentInfo, bool, error) {
	a, ok := f[id]
	return a, ok && a.TenantID == tenant, nil
}

func (f fakeAgents) List(_ context.Context, tenant uint64) ([]AgentInfo, error) {
	var out []AgentInfo
	for _, a := range f {
		if a.TenantID == tenant {
			out = append(out, a)
		}
	}
	return out, nil
}

// Agents hold roles as users do, on records too (forge 07j): a grant on one
// account gives its role on that account and, by the role's row rules, on
// its messages; a revoke fails the next check; a retired agent may nothing.
func TestAgentGrants(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "record"}, Parent: "tenant", Fence: "app",
		Actions: []Action{{Name: "read", Class: ClassRead}, {Name: "create", Class: ClassCreate}},
	})
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "connection"}, Parent: "tenant",
		Actions: []Action{{Name: "use", Class: ClassExecute}},
	})
	ContributeAgents(pol.registry)
	Install(pol)
	dir := fakeAgents{50: {ID: 50, TenantID: 1, Name: "Triage", Entity: "agent", App: "agents", CreatedBy: 2, Resource: "tenant:1/app:agents/entity:agent/record:50"}}
	SetAgents(dir)
	t.Cleanup(func() { Install(nil); SetAgents(nil) })

	ids, err := pol.SyncAppRoles(ctx, 1, "mail", []AppRole{
		{ID: "mailSender", Name: "Mail sender", Permissions: []string{"app:mail/entity:account/record.read", "app:mail/entity:message/record.read", "app:mail/entity:message/record.create"},
			Rules: map[string]string{"message": "principal.hasRole('mailSender', record.account)"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := features.AgentPrincipal(1, 50, 2)
	account := "tenant:1/app:mail/entity:account"
	message := "tenant:1/app:mail/entity:message"

	if d := Check(ctx, agent, "record.read", account); d.Allowed {
		t.Fatalf("an agent with no grant read: %s", d.Reason)
	}
	g, err := pol.Grant(ctx, nil, GrantArgs{AgentID: 50, RoleID: ids["mailSender"], Resource: account + "/record:7", By: 2})
	if err != nil || g.UserID != 0 || g.AgentID != 50 {
		t.Fatal(g, err)
	}
	if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: 3, RoleID: RoleEditor, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	if grants, _ := pol.GrantsOf(0); len(grants) != 0 {
		t.Errorf("an agent's grant counted as user 0's: %v", grants)
	}

	for _, c := range []struct {
		action, res, key string
		allowed          bool
		rules            []string
	}{
		{"record.read", account, "account", true, []string{`record._id == "7"`}},
		{"record.read", message, "message", true, []string{`principal.hasRoleOf("mail", 'mailSender', record.account)`}},
		{"record.create", message, "message", true, []string{`principal.hasRoleOf("mail", 'mailSender', record.account)`}},
		{"record.create", account, "account", false, nil},                        // the role cannot create accounts
		{"record.read", "tenant:1/app:mail/entity:folder", "folder", false, nil}, // no rule reaches folders
		{"record.read", "tenant:1/app:tasks/entity:task", "task", false, nil},    // another app
	} {
		d := Check(ctx, agent, c.action, c.res)
		rules, restricted := RowRules(ctx, agent, c.action, c.res, c.key)
		if d.Allowed != c.allowed || c.allowed && (!restricted || !slices.Equal(rules, c.rules)) {
			t.Errorf("%s on %s: %v (%s), rules %v %v", c.action, c.res, d.Allowed, d.Reason, rules, restricted)
		}
	}
	if !HasRole(ctx, agent, "mailSender", "7") || !HasRole(ctx, agent, "mailSender", map[string]any{"id": "7"}) {
		t.Error("hasRole on the granted account")
	}
	if ids, all := HeldRecords(ctx, agent, "account", []string{"other", "mailSender"}); !slices.Equal(ids, []string{"7"}) || all {
		t.Errorf("held on %v, %v", ids, all)
	}
	if ids, _ := HeldRecords(ctx, agent, "message", []string{"mailSender"}); len(ids) != 0 {
		t.Errorf("a grant on an account is one on messages %v", ids)
	}
	if ids, _ := HeldRecords(ctx, agent, "account", []string{"other"}); len(ids) != 0 {
		t.Errorf("a role not held is held on %v", ids)
	}
	if HasRole(ctx, agent, "mailSender", "8") || HasRole(ctx, features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}, "mailSender", "7") {
		t.Error("hasRole beyond the grant")
	}

	// A grant on a connection, checked as any other resource
	pol.Grant(ctx, nil, GrantArgs{AgentID: 50, RoleID: RoleEditor, Resource: "tenant:1/connectors:mail/connection:c1"})
	if !Check(ctx, agent, "connection.use", "tenant:1/connectors:mail/connection:c1").Allowed || Check(ctx, agent, "connection.use", "tenant:1/connectors:mail/connection:c2").Allowed {
		t.Error("an agent's grant on one connection")
	}

	// Revoking fails the next check
	if _, err := pol.Revoke(ctx, nil, g.ID, 2); err != nil {
		t.Fatal(err)
	}
	if Check(ctx, agent, "record.read", account).Allowed {
		t.Error("a revoked grant still allowed")
	}

	// Using an agent: its creator, and who holds agent.use on its record
	if _, err := MayUseAgent(ctx, features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}, 50); err != nil {
		t.Errorf("the creator may use the agent: %v", err)
	}
	if _, err := MayUseAgent(ctx, features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}, 50); err == nil {
		t.Error("an Editor used an app's agent behind the fence")
	}
	p, err := AsAgent(ctx, features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}, 50)
	if err != nil || p.Kind != features.PrincipalAgent || p.AgentID != 50 || p.OnBehalfOf != 2 {
		t.Errorf("AsAgent: %+v %v", p, err)
	}

	// A retired agent may nothing
	delete(dir, 50)
	if d := Check(ctx, agent, "connection.use", "tenant:1/connectors:mail/connection:c1"); d.Allowed {
		t.Error("a retired agent was allowed")
	}
}

// An agent searches as its maker may (forge 15a): every agent holds
// retrieval.read in its own tenant, and its volume.read is decided by the
// grants of the person its run acts for, never its own.
func TestAgentRetrievalAccess(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "retrieval"}, Parent: "tenant",
		Actions: []Action{{Name: "read", Class: ClassRead, Agents: true}},
	})
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "volume"}, Parent: "tenant",
		Actions: []Action{{Name: "read", Class: ClassRead, AsMaker: true}},
	})
	ContributeAgents(pol.registry)
	Install(pol)
	SetAgents(fakeAgents{50: {ID: 50, TenantID: 1, Name: "Reply", Entity: "agent", CreatedBy: 2, Resource: "tenant:1/entity:agent/record:50"}})
	t.Cleanup(func() { Install(nil); SetAgents(nil) })

	// Ana (2) may read the Support Volume (7), not HR (8)
	if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: 2, RoleID: RoleViewer, Resource: "tenant:1/volume:7"}); err != nil {
		t.Fatal(err)
	}
	// A grant to the agent itself on HR gives it nothing
	if _, err := pol.Grant(ctx, nil, GrantArgs{AgentID: 50, RoleID: RoleViewer, Resource: "tenant:1/volume:8"}); err != nil {
		t.Fatal(err)
	}
	forAna := features.AgentPrincipal(1, 50, 2)
	if d := Check(ctx, forAna, "retrieval.read", "tenant:1"); !d.Allowed {
		t.Errorf("an agent may not search: %s", d.Reason)
	}
	if Check(ctx, features.AgentPrincipal(1, 50, 2), "retrieval.read", "tenant:9").Allowed {
		t.Error("an agent searched another tenant")
	}
	if d := Check(ctx, forAna, "volume.read", "tenant:1/volume:7"); !d.Allowed {
		t.Errorf("the agent cannot read what Ana can: %s", d.Reason)
	}
	if Check(ctx, forAna, "volume.read", "tenant:1/volume:8").Allowed {
		t.Error("the agent read a Library Ana cannot, by its own grant")
	}
	if Check(ctx, features.AgentPrincipal(1, 50, 3), "volume.read", "tenant:1/volume:7").Allowed {
		t.Error("acting for Bo, who cannot read it, the agent read Support")
	}
	if Check(ctx, features.AgentPrincipal(1, 50, 0), "volume.read", "tenant:1/volume:7").Allowed {
		t.Error("a run acting for no one read a Library")
	}
}

// Whose memory an agent's run searches is set by its caller and never
// widened (forge 15a): a person names only themselves, an app any person,
// an agent's run keeps its own in what it starts.
func TestMemoryOfNeverWidens(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ContributeAgents(pol.registry)
	Install(pol)
	SetAgents(fakeAgents{50: {ID: 50, TenantID: 1, App: "mail", CreatedBy: 2, Resource: "tenant:1/entity:agent/record:50"},
		51: {ID: 51, TenantID: 1, App: "mail", CreatedBy: 2, Resource: "tenant:1/entity:agent/record:51"}})
	t.Cleanup(func() { Install(nil); SetAgents(nil) })

	ana := features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}
	app := features.AppPrincipal(1, "mail")
	if MayRemember(ana, 2) != nil || MayRemember(ana, 0) != nil {
		t.Error("Ana may let an agent search her own memory, or none")
	}
	if MayRemember(ana, 3) == nil {
		t.Error("Ana let an agent search Bo's memory")
	}
	if MayRemember(app, 3) != nil {
		t.Error("a host app names its subject's owner")
	}
	run, err := AsAgent(ctx, app, 50)
	if err != nil || run.MemoryOf != 0 {
		t.Fatalf("an app's AsAgent: %+v %v", run, err)
	}
	run.MemoryOf = 2
	nested, err := AsAgent(ctx, run, 50)
	if err != nil || nested.MemoryOf != 2 {
		t.Fatalf("a nested run lost its memory owner: %+v %v", nested, err)
	}
	if MayRemember(nested, 3) == nil {
		t.Error("a nested run widened its memory to Bo's")
	}
	if MayRemember(nested, 2) != nil {
		t.Error("a nested run may keep its own memory owner")
	}
	if ref := nested.Ref(); ref.In(1).MemoryOf != 2 {
		t.Error("a job an agent's run enqueues lost its memory owner")
	}
}

// A person passes an app role they hold on to an agent they made without
// grant.write (099-022: a Marketer publishing a workflow), but not a role
// they lack, nor to another person's agent, nor to a person.
func TestPassRoleToOwnAgent(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "record"}, Parent: "tenant", Fence: "app",
		Actions: []Action{{Name: "read", Class: ClassRead}, {Name: "create", Class: ClassCreate}},
	})
	ContributeAgents(pol.registry)
	Install(pol)
	SetAgents(fakeAgents{
		50: {ID: 50, TenantID: 1, Name: "Sequence", Entity: "wfWorkflow", App: "workflows", CreatedBy: 2, Resource: "tenant:1/app:workflows/entity:wfWorkflow/record:50"},
		51: {ID: 51, TenantID: 1, Name: "Other", Entity: "wfWorkflow", App: "workflows", CreatedBy: 3, Resource: "tenant:1/app:workflows/entity:wfWorkflow/record:51"},
	})
	t.Cleanup(func() { Install(nil); SetAgents(nil) })

	ids, err := pol.SyncAppRoles(ctx, 1, "gtm", []AppRole{
		{ID: "marketer", Name: "Marketer", Permissions: []string{"app:gtm/entity:gtmCampaign/record.read", "app:gtm/entity:gtmCampaign/record.create"}},
		{ID: "admin", Name: "GTM admin", Permissions: []string{"app:gtm/entity:gtmSettings/record.create"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range []uint64{2, 3} {
		if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: uid, RoleID: RoleEditor, Resource: "tenant:1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: uid, RoleID: ids["marketer"], Resource: "tenant:1"}); err != nil {
			t.Fatal(err)
		}
	}
	roles, _ := pol.Roles()
	marketer, admin := roles[ids["marketer"]], roles[ids["admin"]]
	ana := features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}

	if d := pol.MayGrant(ctx, ana, marketer, "tenant:1"); d.Allowed {
		t.Fatalf("an Editor granted without grant.write: %s", d.Reason)
	}
	for _, c := range []struct {
		name    string
		role    Role
		agent   uint64
		allowed bool
	}{
		{"her own agent, a role she holds", marketer, 50, true},
		{"her own agent, a role she lacks", admin, 50, false},
		{"another person's agent", marketer, 51, false},
		{"no agent (a person)", marketer, 0, false},
		{"an agent that does not exist", marketer, 99, false},
		{"a tenant role she holds", roles[RoleEditor], 50, false},
	} {
		if d := pol.MayGrantAgent(ctx, ana, c.role, "tenant:1", c.agent); d.Allowed != c.allowed {
			t.Errorf("%s: %v (%s)", c.name, d.Allowed, d.Reason)
		}
	}
	// The agent then holds the role, as granted
	if _, err := pol.Grant(ctx, nil, GrantArgs{AgentID: 50, RoleID: marketer.ID, Resource: "tenant:1", By: 2}); err != nil {
		t.Fatal(err)
	}
	if !Check(ctx, features.AgentPrincipal(1, 50, 2), "record.create", "tenant:1/app:gtm/entity:gtmCampaign").Allowed {
		t.Error("the agent does not hold the role passed on")
	}
}
