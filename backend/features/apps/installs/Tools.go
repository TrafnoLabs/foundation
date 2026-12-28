package installs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// ContributeTools adds the installed apps' manifest tools (forge 07j) to
// every round's and run's tools: <appId>.<name>, run by the installed
// version's copy of its function graph as the calling principal.
func ContributeTools(reg *extensions.Registry, deps func() Deps) {
	tools.Sources.Register(reg, tools.Source{
		Descriptor: extensions.Descriptor{ID: "apps", Source: "apps"},
		Tools: func(args features.ServiceArgs) []tools.Tool {
			return InstalledTools(args, reg, deps())
		},
		Find: func(args features.ServiceArgs, id string) (tools.Tool, bool) {
			app, name, _ := strings.Cut(id, ".")
			d := deps()
			if d.Projections == nil {
				return tools.Tool{}, false
			}
			in, ok := Running(args.Context(), d.Projections, args.Principal.TenantID, app)
			if !ok {
				return tools.Tool{}, false
			}
			t, g, ok := in.Version.Tool(name)
			if !ok {
				return tools.Tool{}, false
			}
			return appTool(d, in.App, t, g, cognition.Nodes.All(reg)), true
		},
	})
}

// InstalledTools are the tools of the apps installed in the principal's
// tenant.
func InstalledTools(args features.ServiceArgs, reg *extensions.Registry, d Deps) []tools.Tool {
	if d.Projections == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	entries, err := d.Projections.Watch(ctx, args.Principal.TenantID, Projector, TargetType+".*")
	if err != nil {
		return nil
	}
	types := cognition.Nodes.All(reg)
	var out []tools.Tool
	for e := range entries {
		if e == nil {
			break
		}
		if e.Deleted {
			continue
		}
		in, err := live.Decode[apps.Install](e.Value)
		if err != nil || !in.Installed() {
			continue
		}
		for _, t := range in.Version.Manifest.Tools {
			if _, g, ok := in.Version.Tool(t.Name); ok {
				out = append(out, appTool(d, in.App, t, g, types))
			}
		}
	}
	return out
}

// CallKeyInput is the On call input a manifest tool's graph declares to
// get the call's idempotency key (tools.Call.Key: a workflow step's
// <step>-<item>, the same however often the step is tried; empty from a
// chat or an agent), so a tool that writes can name what it writes by it
// (forge 62e-2). It is left out of the tool's input schema, and whatever a
// caller passes under that name is replaced.
const CallKeyInput = "callKey"

// appTool is one manifest tool as a server tool.
func appTool(d Deps, app string, t apps.Tool, g cognition.Graph, types []cognition.NodeType) tools.Tool {
	effect := tools.Effect(t.Effect)
	if effect == "" {
		effect = tools.EffectRead
	}
	in, _ := cognition.SignatureOf(g, types)
	id := t.ToolID(app)
	title := t.Title
	if title == "" {
		title = id
	}
	return tools.Tool{
		Descriptor: extensions.Descriptor{ID: id, Source: "app:" + app}, Title: title, Description: t.Description,
		Input: InputSchema(in), Effect: effect, Checks: t.Checks,
		Run: func(call tools.Call) (tools.Result, error) {
			call.Ctx = authz.InApp(call.Context(), app)
			if effect == tools.EffectWrite || effect == tools.EffectExternal {
				if why := authz.HeldFor(call.Context(), call.Principal, app); why != "" {
					return tools.Result{}, errors.New(why)
				}
			}
			inputs := cognition.Values{}
			if len(call.Args) > 0 {
				if err := json.Unmarshal(call.Args, &inputs); err != nil {
					return tools.Result{}, fmt.Errorf("the arguments are not an object: %v", err)
				}
			}
			// A graph that declares callKey gets the call's key (a workflow
			// step's <step>-<item>, forge 62e-2) and nothing else there.
			for _, p := range in {
				if p.ID == CallKeyInput {
					inputs[CallKeyInput] = call.Key
				}
			}
			if d.Nodes.Engine == nil {
				return tools.Result{}, fmt.Errorf("%s cannot run here: there is no engine", id)
			}
			graph := g
			res, err := d.Nodes.Engine.Run(engine.RunArgs{ServiceArgs: call.ServiceArgs, Graph: &graph, Event: cognition.EventCall,
				Inputs: inputs, Trigger: "tool:" + id, Trace: engine.TraceFailures})
			if err != nil {
				msg := err.Error()
				// A refusal of the principal's rights reads as forbidden to
				// the model, so it stops trying
				if strings.Contains(msg, "access_denied") || strings.Contains(msg, "You may not") {
					return tools.Result{}, fmt.Errorf("forbidden: %s", msg)
				}
				return tools.Result{}, fmt.Errorf("%s failed: %s", id, msg)
			}
			return resultOf(app, res.Outputs), nil
		},
	}
}

// Passage is one item of a tool graph's `passages` output (forge 26j-1):
// something the model may cite as [n], such as a message, opened by its
// workbench link.
type Passage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Link     string `json:"link"`
	Entity   string `json:"entity"`
	RecordID string `json:"recordId"`
	Key      string `json:"key"`
}

// resultOf turns a tool graph's outputs into its result. Two outputs are
// read rather than passed on (forge 26j-1): `passages`, a list of Passage,
// become the result's citable segments (source `app:<appId>`), numbered
// [n] by the round or run, and `summary`, text, the line the chat shows
// for the call. Every other output is the content the model reads.
func resultOf(app string, outputs cognition.Values) tools.Result {
	content := map[string]any{}
	for k, v := range outputs {
		content[k] = v
	}
	var out tools.Result
	if s, ok := content["summary"].(string); ok {
		out.Summary = s
		delete(content, "summary")
	}
	if v, ok := content["passages"]; ok {
		delete(content, "passages")
		out.Segments = passagesOf(app, v)
		content["passages"] = len(out.Segments)
	}
	out.Content = content
	return out
}

// passagesOf reads a `passages` output, keeping the passages with text.
func passagesOf(app string, v any) []retrieval.Scored {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var ps []Passage
	if json.Unmarshal(raw, &ps) != nil {
		return nil
	}
	var out []retrieval.Scored
	for i, p := range ps {
		if strings.TrimSpace(p.Text) == "" {
			continue
		}
		id := p.ID
		if id == "" {
			id = p.RecordID
		}
		if id == "" {
			id = fmt.Sprintf("%d", i+1)
		}
		key := p.Key
		if key == "" {
			key = id
		}
		title := p.Title
		if title == "" {
			title = id
		}
		out = append(out, retrieval.Scored{Segment: retrieval.Segment{
			SourceID: "app:" + app, ID: id, Key: key, Title: title, Text: p.Text,
			Location: retrieval.Location{Entity: p.Entity, RecordID: p.RecordID, Link: p.Link},
		}, Reason: "tool"})
	}
	return out
}

// InputSchema is a JSON Schema object of a function graph's inputs: its
// On call outputs, each a property, required unless optional.
func InputSchema(pins []cognition.Pin) json.RawMessage {
	props := map[string]any{}
	required := []string{}
	for _, p := range pins {
		if p.ID == CallKeyInput {
			continue // the caller's key, never the model's
		}
		s := map[string]any{}
		switch t := p.Type; {
		case t == "string":
			s["type"] = "string"
		case t == "number":
			s["type"] = "number"
		case t == "bool":
			s["type"] = "boolean"
		case strings.HasSuffix(t, "[]"):
			s["type"] = "array"
		}
		desc := p.Description
		if desc == "" {
			desc = p.Name
		}
		if desc != "" {
			s["description"] = desc
		}
		props[p.ID] = s
		if !p.Optional {
			required = append(required, p.ID)
		}
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "required": required})
	return raw
}
