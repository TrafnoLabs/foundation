package apptools_test

import (
	"encoding/json"
	"github.com/SgtFlame/foundation/backend/features/activity"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/connectorstest"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/connectors/scripted"
	"github.com/SgtFlame/foundation/backend/features/conversation/made"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	"github.com/SgtFlame/foundation/backend/features/workspace"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	appdiff "github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	chroniclenodes "github.com/SgtFlame/foundation/backend/features/chronicle/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/infra"
	infraapply "github.com/SgtFlame/foundation/backend/features/infra/apply"
	"github.com/SgtFlame/foundation/backend/features/infra/infratest"
	infranodes "github.com/SgtFlame/foundation/backend/features/infra/nodes"
	infraproviders "github.com/SgtFlame/foundation/backend/features/infra/providers/builtin"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	retrievaltools "github.com/SgtFlame/foundation/backend/features/retrieval/tools"
	"github.com/SgtFlame/foundation/backend/features/tools"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
	"github.com/SgtFlame/foundation/backend/features/wiring"
)

// everything is a registry with every feature's components, node types and
// commands, as serve.go contributes them, and the forge.* tools.
func everything(t *testing.T) *extensions.Registry {
	reg := extensions.NewRegistry()
	reg.Declare(cognition.Nodes, cognition.Graphs, cognition.Types, cognition.Kinds, cognition.Conversions, tools.Tools,
		live.Commands, live.Projectors, live.Queries, live.Calls, live.Extensions, ui.Components, connectors.Contracts, connectors.Types)
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	chroniclenodes.Contribute(reg, func() chroniclenodes.Deps { return chroniclenodes.Deps{} })
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{} })
	conversationnodes.ContributeRunMode(reg, func() toolsnodes.Deps { return toolsnodes.Deps{} })
	retrievaltools.Contribute(reg, func() retrievalservice.Service { return nil })
	if err := uicomponents.Contribute(reg); err != nil {
		t.Fatal(err)
	}
	drafts.Contribute(reg, func() drafts.Deps { return drafts.Deps{} })
	livenodes.Contribute(reg, func() livenodes.Deps { return livenodes.Deps{} })
	uinodes.Contribute(reg)
	entities.Contribute(reg, func() entities.Deps { return entities.Deps{} })
	recordsdata.Contribute(reg, func() recordsdata.Deps { return recordsdata.Deps{} })
	recordsnodes.Contribute(reg, func() recordsdata.Deps { return recordsdata.Deps{} })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabs.Deps{} })
	manifests.Contribute(reg, func() manifests.Deps { return manifests.Deps{} })
	branches.Contribute(reg, func() branches.Deps { return branches.Deps{} })
	installs.Contribute(reg, func() installs.Deps { return installs.Deps{} })
	ops.Contribute(reg)
	activity.Contribute(reg, activity.NewRecorder(func() activity.Deps { return activity.Deps{} }))
	ops.ContributeUndo(reg, func() ops.Deps { return ops.Deps{} })
	made.Contribute(reg, func() made.Deps { return made.Deps{} })                // chat.mode.* (forge 15h)
	workspace.Contribute(reg, func() workspace.Deps { return workspace.Deps{} }) // workspace.* (forge 16a)
	apptools.ContributeForge(reg, func() apptools.ForgeDeps { return apptools.ForgeDeps{} })
	apptools.ContributeApply(reg, func() apptools.ForgeDeps { return apptools.ForgeDeps{} })
	apptools.ContributeTest(reg, func() apptools.ForgeDeps { return apptools.ForgeDeps{} })
	apptools.ContributeSandbox(reg, func() apptools.ForgeDeps { return apptools.ForgeDeps{} })
	jobs.Contribute(reg, func() jobs.Deps { return jobs.Deps{} })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobsnodes.Deps{} })
	authznodes.Contribute(reg)
	textnodes.Contribute(reg)                                                                                   // Text diff, Anchor resolve (forge 18b)
	appdiff.Contribute(reg)                                                                                     // Structured diff (forge 19d)
	branches.ContributeTrigger(reg)                                                                             // On app branch merged (forge 19f)
	textnodes.ContributeTranscripts(reg, func() textnodes.TranscriptDeps { return textnodes.TranscriptDeps{} }) // Parse transcript (forge 18e)
	kbnodes.Contribute(reg, func() collabservice.Service { return nil })                                        // Edit text together (forge 18c)
	authz.ContributeAgents(reg)
	kblive.Contribute(reg, func() string { return "" })
	connectors.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connections.Contribute(reg, func() connections.Deps { return connections.Deps{} })
	oauth.Contribute(reg, func() oauth.Deps { return oauth.Deps{} }) // connection.signIn (forge 26a-1)
	scripted.Contribute(reg, func() scripted.Deps { return scripted.Deps{} })
	game.Contribute(reg, func() game.Deps { return game.Deps{} })                   // forge 360 V1
	infra.Contribute(reg, func() infra.Deps { return infra.Deps{} })                // forge 22a
	infratest.Contribute(reg)                                                       // forge 22c
	infraproviders.Contribute(reg)                                                  // forge 22g
	infranodes.Contribute(reg, func() infranodes.Deps { return infranodes.Deps{} }) // forge 22e
	infraapply.Contribute(reg, func() infraapply.Deps { return infraapply.Deps{} }) // forge 22f
	connectorstest.Contribute(reg)                                                  // the builtin contracts a test registry has
	// features wired from their own files (features/wiring): calendar, tasks, …
	if err := wiring.ContributeAll(reg, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

// connectorProblems is the metadata check over every builtin contract and
// type (forge 07b): titles, descriptions, examples and the tool shape.
func connectorProblems(reg *extensions.Registry) []string {
	var out []string
	refs := map[string]connectors.Contract{}
	for _, c := range connectors.Contracts.All(reg) {
		refs[c.Contract.Ref()] = c.Contract
		for _, p := range connectors.CheckContract(c.Contract) {
			out = append(out, "contract "+c.Contract.Ref()+": "+p.String())
		}
	}
	for _, t := range connectors.Types.All(reg) {
		for _, p := range connectors.CheckType(t.Type, func(ref string) (connectors.Contract, bool) { c, ok := refs[ref]; return c, ok }) {
			out = append(out, "connector type "+t.Type.ID+": "+p.String())
		}
		for _, p := range connectors.CheckOAuth(t.Type, func(id string) (connectors.OAuthProvider, bool) { return connectors.OAuthProviderOf(reg, id) }) {
			out = append(out, "connector type "+t.Type.ID+": "+p.String())
		}
	}
	for _, p := range connectors.OAuthProviders.All(reg) { // forge 26a-1
		for _, pr := range connectors.CheckOAuthProvider(p.Provider) {
			out = append(out, "OAuth provider "+p.Provider.ID+": "+pr.String())
		}
	}
	return out
}

// Every catalog item and op carries the metadata a model needs (forge
// 06d): components and node types a title, description, tags and an
// example that fits; every command a description of each field and an
// example its schema accepts. Field types are checked in records.
func TestMetadata(t *testing.T) {
	reg := everything(t)
	for _, c := range ui.Components.All(reg) {
		if c.Title == "" || c.Description == "" || c.Category == "" || len(c.Tags) == 0 || len(c.Examples) == 0 {
			t.Errorf("component %s lacks a title, description, category, tags or an example", c.ID)
		}
	}
	for _, n := range cognition.Nodes.All(reg) {
		if p := cognition.MetaProblems(n); len(p) > 0 || n.Title == "" || len(cognition.TagsOf(n)) == 0 {
			t.Errorf("node type %s lacks a title, tags or %v", n.ID, p)
		}
		var ex struct {
			Type   string
			Config map[string]any
		}
		if err := json.Unmarshal(cognition.ExamplesOf(n)[0], &ex); err != nil || ex.Type != n.ID {
			t.Errorf("node type %s's example is not {type: %q, config}: %v", n.ID, n.ID, err)
			continue
		}
		for _, r := range cognition.ConfigRequired(n.Config) {
			if _, ok := ex.Config[r]; !ok {
				t.Errorf("node type %s's example has no %s, which its config requires: give it Examples", n.ID, r)
			}
		}
		raw, _ := json.Marshal(ex.Config)
		if _, err := n.PinsOf(raw); err != nil {
			t.Errorf("node type %s's example config: %v", n.ID, err)
		}
	}
	for _, p := range connectorProblems(reg) {
		t.Error(p)
	}
	for _, c := range live.Commands.All(reg) {
		if c.Internal {
			continue
		}
		var s struct {
			Properties map[string]struct{ Description string }
		}
		if err := json.Unmarshal(c.Args, &s); err != nil {
			t.Errorf("%s's args schema: %v", c.ID, err)
		}
		for k, p := range s.Properties {
			if p.Description == "" {
				t.Errorf("%s's field %s has no description", c.ID, k)
			}
		}
		if len(c.Examples) == 0 {
			t.Errorf("%s has no example", c.ID)
		} else if err := tools.CheckArgs(c.Args, c.Examples[0]); err != nil {
			t.Errorf("%s's example: %v", c.ID, err)
		}
	}
}

// Every query says whether a model outside Axiom may read it (forge 77g-1):
// one that says nothing is refused to models, which should be a decision.
func TestQueriesSayWhetherModelsMayRead(t *testing.T) {
	for _, q := range live.Queries.All(everything(t)) {
		if q.Model != live.ModelMay && q.Model != live.ModelNever {
			t.Errorf("query %s: set Model to live.ModelMay (it leaves out or notes what is closed to AI) or live.ModelNever", q.ID)
		}
	}
}

// The connector check refuses a builtin type whose contract has an
// undescribed operation, or one past a tool name's length.
func TestMetadataRefusesBadConnectors(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(connectors.Contracts, connectors.Types)
	bad := connectorstest.Contract()
	bad.Operations[0].Description = ""
	bad.Operations[1].ID = strings.Repeat("y", 70)
	connectors.ContributeBuiltins(reg, "test", []connectors.Contract{bad}, connectorstest.Types())
	got := strings.Join(connectorProblems(reg), "\n")
	if !strings.Contains(got, "operations.echo.description") || !strings.Contains(got, "more than a tool name's 64") {
		t.Errorf("problems: %s", got)
	}
}

// run runs a registered tool.
func run(t *testing.T, reg *extensions.Registry, id string, args any) (tools.Result, error) {
	t.Helper()
	i := slices.IndexFunc(tools.Tools.All(reg), func(tl tools.Tool) bool { return tl.ID == id })
	if i < 0 {
		t.Fatalf("no tool %s", id)
	}
	raw, _ := json.Marshal(args)
	return tools.Tools.All(reg)[i].Run(tools.Call{ServiceArgs: features.ServiceArgs{Principal: features.LocalPrincipal()}, Args: raw})
}

// The catalog's areas without a live store: components, nodes, fields and
// the empty connectors; a search ranks title and tag matches first.
func TestCatalog(t *testing.T) {
	reg := everything(t)
	items := func(args map[string]any) []apptools.Item {
		t.Helper()
		res, err := run(t, reg, "forge.catalog", args)
		if err != nil {
			t.Fatalf("forge.catalog %v: %v", args, err)
		}
		return res.Content["items"].([]apptools.Item)
	}
	if got := items(map[string]any{"area": "fields"}); len(got) == 0 || got[0].Ref != "field:autoNumber" {
		t.Errorf("fields: %+v", got)
	}
	got0 := items(map[string]any{"area": "connectors"})
	if !slices.ContainsFunc(got0, func(it apptools.Item) bool { return it.Ref == "contract:test.echo@1" }) ||
		!slices.ContainsFunc(got0, func(it apptools.Item) bool { return it.Ref == "connector:test.secure" }) {
		t.Errorf("connectors: %+v", got0)
	}
	got := items(map[string]any{"search": "money"})
	if len(got) == 0 || got[0].Ref != "field:money" {
		t.Errorf("money: %+v", got)
	}
	got = items(map[string]any{"area": "nodes", "search": "branch"})
	if !slices.ContainsFunc(got, func(it apptools.Item) bool { return it.Ref == "node:flow.branch" }) {
		t.Errorf("branch: %+v", got)
	}
	for _, it := range items(map[string]any{"area": "components"}) {
		if !strings.HasPrefix(it.Ref, "component:") || it.Title == "" {
			t.Errorf("component item %+v", it)
		}
	}
	if _, err := run(t, reg, "forge.catalog", map[string]any{"area": "widgets"}); err == nil {
		t.Error("an unknown area was searched")
	}

	describe := func(ref string) map[string]any {
		t.Helper()
		res, err := run(t, reg, "forge.describe", map[string]any{"ref": ref})
		if err != nil {
			t.Fatalf("forge.describe %s: %v", ref, err)
		}
		return res.Content
	}
	if d := describe("component:mui.button"); d["props"] == nil || d["examples"] == nil {
		t.Errorf("mui.button: %v", d)
	}
	if d := describe("node:records.get"); !strings.Contains(string(d["examples"].([]json.RawMessage)[0]), `"entity":"task"`) {
		t.Errorf("records.get: %v", d["examples"])
	}
	if d := describe("field:rollup"); d["computed"] != true {
		t.Errorf("rollup: %v", d)
	}
	if d := describe("contract:test.echo@1"); d["contract"] == nil || d["area"] != "connectors" {
		t.Errorf("contract: %v", d)
	}
	if d := describe("connector:test.echo"); d["type"] == nil {
		t.Errorf("connector: %v", d)
	}
	for _, ref := range []string{"component:mui.nope", "node:nope", "field:nope", "connector:smtp", "contract:nope@1", "button"} {
		if _, err := run(t, reg, "forge.describe", map[string]any{"ref": ref}); err == nil {
			t.Errorf("%s was described", ref)
		}
	}
}
