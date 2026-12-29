package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/samber/oops"
	"gorm.io/gorm"
)

// toy contributes a start event, an exec node that appends to its input, a
// pure node that doubles a number (counting its calls), a pure node that
// tests a string, and a failing node.
type toy struct {
	doubled int
}

func (t *toy) contribute(reg *extensions.Registry) {
	cognitionnodes.Contribute(reg)
	t.register(reg)
	t.registerData(reg)
}

// described registers a node type with the metadata every one needs.
func described(reg *extensions.Registry, n cognition.NodeType) {
	n.Description, n.Example = "test node "+n.ID, "a test"
	for _, pins := range [][]cognition.Pin{n.Pins.In, n.Pins.Out} {
		for j := range pins {
			pins[j].Description = "a pin"
		}
	}
	cognition.Nodes.Register(reg, n)
}

func (t *toy) register(reg *extensions.Registry) {
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.start"}, Title: "Start", Event: true,
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("n", "N", "number", ""), cognition.DataPin("s", "S", "string", "")}},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.where"}, Title: "Where",
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.DataPin("out", "Out", "string", "")}},
		Run: func(x *cognition.Exec, _ cognition.Values) (cognition.Values, string, error) {
			return cognition.Values{"out": x.Meta.Workspace.String()}, "", nil
		},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.append"}, Title: "Append",
		Pins: cognition.Pins{
			In:  []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("s", "S", "string", ""), {ID: "n", Name: "N", Type: "number", Optional: true}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("s", "S", "string", "")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "s")
			n, _ := cognition.Get[int](in, "n")
			return cognition.Values{"s": s + strings.Repeat("!", n) + "@" + x.Meta.NodeID}, cognition.Then, nil
		},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.double"}, Title: "Double",
		Pins: cognition.Pins{In: []cognition.Pin{cognition.DataPin("n", "N", "number", "")}, Out: []cognition.Pin{cognition.DataPin("n", "N", "number", "")}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			t.doubled++
			n, err := cognition.Get[int](in, "n")
			return cognition.Values{"n": 2 * n, "big": uint64(1) << 60}, "", err
		},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.flag"}, Title: "Flag",
		Pins: cognition.Pins{In: []cognition.Pin{cognition.DataPin("s", "S", "string", "")}, Out: []cognition.Pin{cognition.DataPin("b", "B", "bool", "")}},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "s")
			return cognition.Values{"b": s == "go"}, "", nil
		},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.fail"}, Title: "Fail",
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, "")}, Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")}},
		Run: func(*cognition.Exec, cognition.Values) (cognition.Values, string, error) {
			return nil, "", errors.New("boom")
		},
	})
}

func (t *toy) registerData(reg *extensions.Registry) {
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.list"}, Title: "List",
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.DataPin("out", "Out", cognition.Any, "")}},
		Run: func(*cognition.Exec, cognition.Values) (cognition.Values, string, error) {
			return cognition.Values{"out": []any{"a", "b", "c"}}, "", nil
		},
	})
	described(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "test.concat"}, Title: "Concat",
		Pins: cognition.Pins{
			In:  []cognition.Pin{{ID: "a", Name: "A", Type: "string", Optional: true}, cognition.DataPin("b", "B", "string", "")},
			Out: []cognition.Pin{cognition.DataPin("out", "Out", "string", "")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			a, _ := cognition.Get[string](in, "a")
			b, err := cognition.Get[string](in, "b")
			return cognition.Values{"out": a + b}, "", err
		},
	})
}

func edge(from, fromPin, to, toPin string) cognition.Edge {
	return cognition.Edge{From: cognition.PinRef{Node: from, Pin: fromPin}, To: cognition.PinRef{Node: to, Pin: toPin}}
}

func returns(typ string) json.RawMessage {
	return json.RawMessage(`{"outputs": [{"id": "out", "type": "` + typ + `"}]}`)
}

// linear: start → a → b → return, with a pure double node feeding both a and b.
func linear() cognition.Graph {
	return cognition.Graph{Name: "Linear", Kind: "test", Version: 3,
		Nodes: []cognition.Node{
			{ID: "start", Type: "test.start"}, {ID: "double", Type: "test.double"},
			{ID: "a", Type: "test.append"}, {ID: "b", Type: "test.append"},
			{ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{
			edge("start", "then", "a", "then"), edge("a", "then", "b", "then"), edge("b", "then", "ret", "then"),
			edge("start", "n", "double", "n"), edge("double", "n", "a", "n"), edge("double", "n", "b", "n"),
			edge("start", "s", "a", "s"), edge("a", "s", "b", "s"), edge("b", "s", "ret", "out"),
		},
	}
}

func newEngine(t *testing.T, graphs map[string]cognition.Graph) (*Engine, *toy, *gorm.DB) {
	t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, cognition.Models()...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	tt := &toy{}
	tt.contribute(reg)
	for id, g := range graphs {
		cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: id}, Graph: g})
	}
	e := New(traces.In(gdb), reg, nil)
	t.Cleanup(e.purges.Wait)
	return e, tt, gdb
}

func args() features.ServiceArgs {
	a := features.BackgroundArgs(context.Background())
	a.Principal = features.LocalPrincipal()
	a.Meta.ConversationID = 7
	return a
}

func TestLinearRunPullsPureNodesOnceAndRecordsTheTrace(t *testing.T) {
	e, tt, gdb := newEngine(t, map[string]cognition.Graph{"linear": linear()})
	res, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "linear", Event: "test.start", Inputs: cognition.Values{"n": 1, "s": "x"}, Trigger: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Outputs["out"]; got != "x!!@a!!@b" {
		t.Errorf("out = %v", got)
	}
	if tt.doubled != 1 {
		t.Errorf("the pure node ran %d times, want once per run", tt.doubled)
	}

	var run cognition.Run
	if err := gdb.First(&run, res.RunID).Error; err != nil {
		t.Fatal(err)
	}
	if run.Status != cognition.StatusOK || run.GraphVersion != 3 || run.Event != "start" || run.ConversationID != 7 || run.Steps != 5 {
		t.Errorf("run = %+v", run)
	}
	var steps []cognition.Step
	gdb.Where("run_id = ?", run.ID).Order("seq").Find(&steps)
	var order []string
	for _, s := range steps {
		order = append(order, s.NodeID+":"+s.ExecPin)
	}
	if got := strings.Join(order, " "); got != "start:then double: a:then b:then ret:" {
		t.Errorf("steps = %s", got)
	}
	if !strings.Contains(steps[1].Outputs, `"big":"1152921504606846976"`) {
		t.Errorf("a uint64 beyond 2^53 is not captured as a string: %s", steps[1].Outputs)
	}
}

func TestBranchFollowsTheCondition(t *testing.T) {
	g := cognition.Graph{
		Nodes: []cognition.Node{
			{ID: "start", Type: "test.start"}, {ID: "cond", Type: "test.flag"}, {ID: "if", Type: "flow.branch"},
			{ID: "yes", Type: "test.append"}, {ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{
			edge("start", "then", "if", "then"), edge("if", "true", "yes", "then"), edge("yes", "then", "ret", "then"),
			edge("start", "s", "cond", "s"), edge("cond", "b", "if", "condition"),
			edge("start", "s", "yes", "s"), edge("yes", "s", "ret", "out"),
		},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"g": g})
	res, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "g", Event: "test.start", Inputs: cognition.Values{"s": "go"}})
	if err != nil || res.Outputs["out"] != "go@yes" {
		t.Errorf("true: %v, %v", res.Outputs, err)
	}
	res, err = e.Run(RunArgs{ServiceArgs: args(), GraphID: "g", Event: "test.start", Inputs: cognition.Values{"s": "stop"}})
	if err != nil || len(res.Outputs) != 0 {
		t.Errorf("false ends the run with no outputs: %v, %v", res.Outputs, err)
	}
}

func TestFailuresAreRecordedOnTheirNode(t *testing.T) {
	g := linear()
	g.Nodes = append(g.Nodes, cognition.Node{ID: "boom", Type: "test.fail"})
	g.Edges[1] = edge("a", "then", "boom", "then")
	g.Edges = append(g.Edges, edge("boom", "then", "b", "then"))
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"g": g})
	res, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "g", Event: "test.start", Inputs: cognition.Values{"n": 0, "s": ""}})
	if err == nil || !strings.Contains(err.Error(), "Fail failed: boom") {
		t.Fatalf("err = %v", err)
	}
	var run cognition.Run
	gdb.First(&run, res.RunID)
	if run.Status != cognition.StatusFailed || run.FailedNode != "boom" || !strings.Contains(run.Error, "boom") {
		t.Errorf("run = %+v", run)
	}
	var step cognition.Step
	gdb.Where("run_id = ? AND node_id = ?", run.ID, "boom").First(&step)
	if step.Error == "" {
		t.Error("the failed step has no error")
	}
}

func TestStepLimit(t *testing.T) {
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"linear": linear()})
	e.config = sections{`{"maxSteps": 3}`}
	_, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "linear", Event: "test.start", Inputs: cognition.Values{"n": 1}})
	if err == nil || !strings.Contains(err.Error(), "more than 3 nodes") {
		t.Fatalf("err = %v", err)
	}
	var run cognition.Run
	gdb.Last(&run)
	if run.FailedNode != "b" {
		t.Errorf("failed on %q, want b", run.FailedNode)
	}
}

func TestUnknownGraphAndEvent(t *testing.T) {
	e, _, _ := newEngine(t, map[string]cognition.Graph{"linear": linear()})
	if _, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "nope", Event: "test.start"}); err == nil {
		t.Error("an unknown graph ran")
	}
	if _, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "linear", Event: "event.reply"}); err == nil {
		t.Error("an event the graph does not have ran")
	}
}

func TestPurgeKeepsTheLastRunsOrTheRecentOnes(t *testing.T) {
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"linear": linear()})
	p := features.LocalPrincipal()
	old := time.Now().AddDate(0, 0, -30)
	for i := range 5 {
		run := cognition.Run{Tenanted: db.TenantOf(p), Owned: db.OwnedBy(p), GraphID: "linear", StartedAt: old.Add(time.Duration(i) * time.Hour)}
		gdb.Create(&run)
		gdb.Create(&cognition.Step{Tenanted: run.Tenanted, RunID: run.ID, Seq: 1})
	}
	recent := cognition.Run{Tenanted: db.TenantOf(p), Owned: db.OwnedBy(p), GraphID: "other", StartedAt: time.Now()}
	gdb.Create(&recent)
	if err := e.Purge(context.Background(), 2, 7); err != nil {
		t.Fatal(err)
	}
	var runs, steps int64
	gdb.Model(&cognition.Run{}).Count(&runs)
	gdb.Model(&cognition.Step{}).Count(&steps)
	if runs != 3 || steps != 2 {
		t.Errorf("kept %d runs and %d steps, want the last 2 old runs with their steps and the recent one", runs, steps)
	}
}

type sections struct{ cognition string }

func (s sections) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.RawMessage(s.cognition), nil
}

func varConfig(id string) json.RawMessage {
	return json.RawMessage(`{"variable": "` + id + `", "type": "string"}`)
}

func TestForEachRunsItsBodyPerItemWithVariables(t *testing.T) {
	g := cognition.Graph{
		Variables: []cognition.Variable{{ID: "acc", Name: "Acc", Type: "string", Default: ">"}},
		Nodes: []cognition.Node{
			{ID: "start", Type: "test.start"}, {ID: "list", Type: "test.list"}, {ID: "fe", Type: "flow.forEach"},
			{ID: "get", Type: "data.getVariable", Config: varConfig("acc")}, {ID: "cat", Type: "test.concat"},
			{ID: "set", Type: "data.setVariable", Config: varConfig("acc")},
			{ID: "get2", Type: "data.getVariable", Config: varConfig("acc")}, {ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{
			edge("start", "then", "fe", "then"), edge("list", "out", "fe", "list"),
			edge("fe", "body", "set", "then"), edge("get", "value", "cat", "a"), edge("fe", "item", "cat", "b"), edge("cat", "out", "set", "value"),
			edge("fe", "completed", "ret", "then"), edge("get2", "value", "ret", "out"),
		},
	}
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"g": g})
	res, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "g", Event: "test.start"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Outputs["out"]; got != ">abc" {
		t.Errorf("out = %v, want >abc", got)
	}
	var contexts []string
	gdb.Model(&cognition.Step{}).Where("run_id = ? AND node_id = ?", res.RunID, "cat").Order("seq").Pluck("context", &contexts)
	if strings.Join(contexts, " ") != "forEach:fe[0] forEach:fe[1] forEach:fe[2]" {
		t.Errorf("the body's pure node ran in contexts %v, want one per iteration", contexts)
	}
}

func TestEdgesConvertNumbersToText(t *testing.T) {
	g := cognition.Graph{
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "cat", Type: "test.concat"}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "ret", "then"), edge("start", "s", "cat", "a"), edge("start", "n", "cat", "b"), edge("cat", "out", "ret", "out")},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"g": g})
	if res := e.Resolve(g); len(res.Conversions) != 1 || res.Errors() {
		t.Fatalf("conversions %v, problems %v", res.Conversions, res.Problems)
	}
	res, err := e.Run(RunArgs{ServiceArgs: args(), GraphID: "g", Event: "test.start", Inputs: cognition.Values{"s": "go", "n": 2.0}})
	if err != nil || res.Outputs["out"] != "go2" {
		t.Errorf("out = %v, %v", res.Outputs["out"], err)
	}
}

func TestCallGraphRunsTheCalleeAndTracesOnlyFailures(t *testing.T) {
	callee := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "name", "type": "string", "description": "who"}]}`)},
			{ID: "cat", Type: "test.concat"}, {ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("on", "name", "cat", "a"), edge("on", "name", "cat", "b"), edge("cat", "out", "ret", "out")},
	}
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"callee": callee})
	in, out := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "inputs": in, "outputs": out})
	caller := cognition.Graph{ID: "caller",
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "call", Type: "flow.callGraph", Config: cfg}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "call", "then"), edge("start", "s", "call", "name"), edge("call", "then", "ret", "then"), edge("call", "out", "ret", "out")},
	}
	res, err := e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "ab"}, Trace: TraceFailures})
	if err != nil || res.Outputs["out"] != "abab" {
		t.Fatalf("out = %v, %v", res.Outputs["out"], err)
	}
	var runs int64
	gdb.Model(&cognition.Run{}).Count(&runs)
	if res.Traced || runs != 0 || e.Untraced(args(), "caller") != 1 || e.Untraced(args(), "callee") != 1 {
		t.Errorf("traced %v, %d runs stored, untraced %d/%d; want none stored and both counted", res.Traced, runs, e.Untraced(args(), "caller"), e.Untraced(args(), "callee"))
	}

	failing := cognition.Graph{ID: "failing", Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "a", Type: "test.fail"}},
		Edges: []cognition.Edge{edge("start", "then", "a", "then")}}
	res, err = e.Run(RunArgs{ServiceArgs: args(), Graph: &failing, Event: "test.start", Trace: TraceFailures})
	if err == nil || !res.Traced {
		t.Fatalf("a failing run is traced: %v, %v", res.Traced, err)
	}
	var run cognition.Run
	if gdb.First(&run, res.RunID).Error != nil || run.FailedNode != "a" {
		t.Errorf("failed run = %+v", run)
	}
}

// Forge 16e-4: a Call graph's workspace is the one the called run works in; a
// person names only their own.
func TestCallGraphInAWorkspace(t *testing.T) {
	callee := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": []}`)}, {ID: "where", Type: "test.where"}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("where", "out", "ret", "out")},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"callee": callee})
	in, out := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "inputs": in, "outputs": out})
	caller := cognition.Graph{ID: "caller",
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "call", Type: "flow.callGraph", Config: cfg}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "call", "then"), edge("start", "s", "call", "inWorkspace"), edge("call", "then", "ret", "then"), edge("call", "out", "ret", "out")},
	}
	person := args()
	person.Principal = features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 1}
	person.Meta.Workspace = features.WorkspaceRef{UserID: 7, ID: "work"}
	app := person
	app.Principal = features.AppPrincipal(1, "docs")
	for _, c := range []struct {
		as          features.ServiceArgs
		named, want string
	}{{person, "", "7/work"}, {person, "7/novel", "7/novel"}, {person, "8/novel", "refused"}, {person, "novel", "refused"}, {app, "8/novel", "8/novel"}, {app, "", "7/work"}} {
		res, err := e.Run(RunArgs{ServiceArgs: c.as, Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": c.named}, Trace: TraceFailures})
		got := res.Outputs["out"]
		if err != nil {
			got = "refused"
		}
		if got != c.want {
			t.Errorf("%s naming %q worked in %v (%v), want %s", c.as.Principal.Kind, c.named, got, err, c.want)
		}
	}
}

// Forge 35e: a Call graph that catches failures keeps the error a callee
// returns itself (a Return's error output), and reads "" when it gives none.
func TestCallGraphCatchKeepsTheCalleesError(t *testing.T) {
	callee := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "name", "type": "string", "description": "who"}]}`)},
			{ID: "ret", Type: "flow.return", Config: json.RawMessage(`{"outputs": [{"id": "error", "type": "string"}]}`)},
		},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("on", "name", "ret", "error")},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"callee": callee})
	in, out := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "catch": true, "inputs": in, "outputs": out})
	caller := cognition.Graph{ID: "caller",
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "call", Type: "flow.callGraph", Config: cfg}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "call", "then"), edge("start", "s", "call", "name"), edge("call", "then", "ret", "then"), edge("call", "error", "ret", "out")},
	}
	res, err := e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "refused"}})
	if err != nil || res.Outputs["out"] != "refused" {
		t.Fatalf("the callee's error: %v, %v", res.Outputs, err)
	}
}

// Forge 55h-1: in a loop, an output a call gave no value reads as null, never
// as the value an earlier item's call gave.
func TestCallGraphInALoopForgetsTheLastCall(t *testing.T) {
	out := json.RawMessage(`{"outputs": [{"id": "out", "type": "string"}]}`)
	callee := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "name", "type": "string", "description": "who"}]}`)},
			{ID: "is", Type: "data.expression", Config: json.RawMessage(`{"expr": "name == \"b\"", "type": "bool", "inputs": [{"id": "name", "type": "string"}]}`)},
			{ID: "if", Type: "flow.branch"}, {ID: "yes", Type: "flow.return", Config: out}, {ID: "no", Type: "flow.return", Config: out},
		},
		Edges: []cognition.Edge{edge("on", "then", "if", "then"), edge("on", "name", "is", "name"), edge("is", "value", "if", "condition"),
			edge("if", "true", "yes", "then"), edge("on", "name", "yes", "out"), edge("if", "false", "no", "then")},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"callee": callee})
	ins, outs := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "inputs": ins, "outputs": outs})
	caller := cognition.Graph{ID: "caller",
		Variables: []cognition.Variable{{ID: "acc", Name: "Acc", Type: "string", Default: ">"}},
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "list", Type: "test.list"}, {ID: "fe", Type: "flow.forEach"}, {ID: "call", Type: "flow.callGraph", Config: cfg},
			{ID: "get", Type: "data.getVariable", Config: varConfig("acc")}, {ID: "cat", Type: "test.concat"}, {ID: "set", Type: "data.setVariable", Config: varConfig("acc")},
			{ID: "get2", Type: "data.getVariable", Config: varConfig("acc")}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "fe", "then"), edge("list", "out", "fe", "list"), edge("fe", "body", "call", "then"), edge("fe", "item", "call", "name"),
			edge("call", "then", "set", "then"), edge("get", "value", "cat", "a"), edge("call", "out", "cat", "b"), edge("cat", "out", "set", "value"),
			edge("fe", "completed", "ret", "then"), edge("get2", "value", "ret", "out")},
	}
	res, err := e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start"})
	if err != nil || res.Outputs["out"] != ">b" {
		t.Fatalf("out = %v, %v; want >b", res.Outputs["out"], err)
	}
}

// Forge 15b: Call graph's Graph override runs another graph with the same
// signature in place of the configured one, and refuses one that lacks
// the configured graph's inputs or outputs with graph_signature.
func TestCallGraphOverride(t *testing.T) {
	callee := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "name", "type": "string", "description": "who"}]}`)},
			{ID: "cat", Type: "test.concat"}, {ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("on", "name", "cat", "a"), edge("on", "name", "cat", "b"), edge("cat", "out", "ret", "out")},
	}
	// The same signature, another body: it gives the name once
	twin := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "name", "type": "string", "description": "who"}]}`)},
			{ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("on", "name", "ret", "out")},
	}
	other := cognition.Graph{Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "who", "type": "string", "description": "who"}]}`)},
			{ID: "ret", Type: "flow.return", Config: returns("string")},
		},
		Edges: []cognition.Edge{edge("on", "then", "ret", "then"), edge("on", "who", "ret", "out")},
	}
	e, _, _ := newEngine(t, map[string]cognition.Graph{"callee": callee, "twin": twin, "other": other})
	in, out := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "inputs": in, "outputs": out})
	caller := cognition.Graph{ID: "caller",
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "call", Type: "flow.callGraph", Config: cfg}, {ID: "ret", Type: "flow.return", Config: returns("string")}},
		Edges: []cognition.Edge{edge("start", "then", "call", "then"), edge("start", "s", "call", "name"), edge("start", "s", "call", "graphOverride"),
			edge("call", "then", "ret", "then"), edge("call", "out", "ret", "out")},
	}
	// The start node's s is both the name and the override, so name the graphs by it
	res, err := e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "twin"}})
	if err != nil || res.Outputs["out"] != "twin" {
		t.Fatalf("override twin: %v, %v", res.Outputs, err)
	}
	_, err = e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "other"}})
	if err == nil || !strings.Contains(err.Error(), "lacks input name") {
		t.Fatalf("another signature: %v", err)
	}
	if code := codeOf(err); code != "graph_signature" {
		t.Fatalf("code %q, want graph_signature", code)
	}
	if _, err = e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "missing"}}); codeOf(err) != "graph_not_found" {
		t.Fatalf("a missing override: %v", err)
	}
}

func codeOf(err error) string {
	if o, ok := oops.AsOops(err); ok {
		c, _ := o.Code().(string)
		return c
	}
	return ""
}

// Forge 73b-1: a private graph's trace says which nodes ran, and nothing of
// what they handled, in the graphs it calls and in what fails too.
func TestPrivateGraphsKeepNoValues(t *testing.T) {
	callee := linear()
	callee.Nodes[0] = cognition.Node{ID: "on", Type: "event.call", Config: json.RawMessage(`{"outputs": [{"id": "s", "type": "string", "description": "words"}]}`)}
	callee.Nodes = append(callee.Nodes[:1:1], cognition.Node{ID: "a", Type: "test.append"}, cognition.Node{ID: "ret", Type: "flow.return", Config: returns("string")})
	callee.Edges = []cognition.Edge{edge("on", "then", "a", "then"), edge("on", "s", "a", "s"), edge("a", "then", "ret", "then"), edge("a", "s", "ret", "out")}
	callee.Kind = cognition.KindFunction
	e, _, gdb := newEngine(t, map[string]cognition.Graph{"callee": callee})
	in, out := cognition.SignatureOf(callee, e.NodeTypes())
	cfg, _ := json.Marshal(map[string]any{"graph": "callee", "inputs": in, "outputs": out})
	caller := cognition.Graph{ID: "caller", Private: true,
		Nodes: []cognition.Node{{ID: "start", Type: "test.start"}, {ID: "call", Type: "flow.callGraph", Config: cfg}, {ID: "ret", Type: "flow.return", Config: returns("string")}, {ID: "boom", Type: "test.fail"}},
		Edges: []cognition.Edge{edge("start", "then", "call", "then"), edge("start", "s", "call", "s"), edge("call", "then", "ret", "then"), edge("call", "out", "ret", "out")},
	}
	run := func(fails bool) error {
		if fails {
			caller.Edges[2] = edge("call", "then", "boom", "then")
		}
		res, err := e.Run(RunArgs{ServiceArgs: args(), Graph: &caller, Event: "test.start", Inputs: cognition.Values{"s": "lighthouse"}, Trigger: "test"})
		if !fails && (err != nil || !strings.HasPrefix(res.Outputs["out"].(string), "lighthouse")) {
			t.Fatalf("out = %v, %v", res.Outputs, err)
		}
		return err
	}
	_ = run(false)
	if err := run(true); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("who ran it is not told why it failed: %v", err)
	}
	var runs []cognition.Run
	var steps []cognition.Step
	gdb.Find(&runs)
	gdb.Find(&steps)
	if len(runs) != 4 || len(steps) < 10 {
		t.Fatalf("%d runs with %d steps are kept", len(runs), len(steps))
	}
	failed := 0
	for _, r := range runs {
		if r.Outputs != "" || r.Error != "" && r.Error != cognition.NotKept {
			t.Errorf("the run of %s keeps %q %q", r.GraphID, r.Outputs, r.Error)
		}
		if r.FailedNode == "boom" {
			failed++
		}
	}
	for _, s := range steps {
		if s.Inputs != "" || s.Outputs != "" || s.Error != "" && s.Error != cognition.NotKept {
			t.Errorf("%s keeps %q %q %q", s.NodeID, s.Inputs, s.Outputs, s.Error)
		}
	}
	if failed != 1 {
		t.Errorf("%d runs say where they failed", failed)
	}
}
