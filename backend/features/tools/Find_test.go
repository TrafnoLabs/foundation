package tools

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/tools/settings"
)

func named(id, title, description string) Tool {
	return Tool{Descriptor: extensions.Descriptor{ID: id}, Title: title, Description: description, Effect: EffectRead,
		Input: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Run:   func(Call) (Result, error) { return Result{Content: map[string]any{"ok": true}}, nil }}
}

func ids(list []Tool) []string {
	out := []string{}
	for _, t := range list {
		out = append(out, t.ID)
	}
	return out
}

func TestFindRanksByNameThenTitleThenDescription(t *testing.T) {
	list := []Tool{
		named("billing.listInvoices", "List invoices", "Lists the invoices, by customer or state."),
		named("calendar.createEvent", "Create an event", "Puts an event on a calendar."),
		named("calendar.freeSlots", "Free times", "Finds when people are free to meet."),
		named("crm.createDeal", "Create a deal", "Makes a deal for a company, which an invoice may follow."),
		named("tasks.create", "Create a task", "Makes a task in a project."),
	}
	for query, want := range map[string][]string{
		"calendar create event":     {"calendar.createEvent"},
		"calendar_createEvent":      {"calendar.createEvent"},
		"Show me my invoices":       {"billing.listInvoices", "crm.createDeal"},
		"add a task to the project": {"tasks.create"},
		"calendar":                  {"calendar.createEvent", "calendar.freeSlots"},
		"spaceship":                 {},
		"the tool for me":           {},
	} {
		got := ids(Find(list, query))
		if len(got) < len(want) || !slices.Equal(got[:len(want)], want) || len(want) == 0 && len(got) > 0 {
			t.Errorf("%q found %v, want %v first", query, got, want)
		}
	}
}

// forge 15k: a deferred tool's schema is sent only once the model finds it,
// or calls it by its name.
func TestLoopSendsDeferredToolsOnceFound(t *testing.T) {
	list := []Tool{named("kb.search", "Search", "Searches Libraries.")}
	for i := range 40 {
		l := named(fmt.Sprintf("app.op%d", i), "An operation", "Does operation things.")
		l.Deferred = true
		list = append(list, l)
	}
	event := named("calendar.createEvent", "Create an event", "Puts an event on a calendar. Its times are local.")
	event.Deferred = true
	list = append(list, event)
	call := func(name, args string) chatservice.CompleteResponse {
		return chatservice.CompleteResponse{Common: features.OK(), Message: chatservice.Message{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{{Name: name, Args: json.RawMessage(args)}}}}
	}
	chat := &recordingChat{script: []chatservice.CompleteResponse{
		call("tools_find", `{"query":"create event"}`),
		call("calendar_createEvent", `{"id":"1"}`),
		call("app_op7", `{}`), // never found, and its arguments are wrong
		{Common: features.OK(), Message: chatservice.Message{Role: chatservice.RoleAssistant, Content: "done"}},
	}}
	out := Loop{Chat: chat}.Run(RunArgs{CompleteArgs: chatservice.CompleteArgs{ServiceArgs: features.ServiceArgs{Principal: features.LocalPrincipal()}},
		Tools: list, Settings: toolssettings.Defaults})
	sent := func(step int) []string {
		var names []string
		for _, s := range chat.got[step].Tools {
			names = append(names, s.Name)
		}
		return names
	}
	if got := sent(0); !slices.Equal(got, []string{"tools_find", "kb_search"}) {
		t.Fatalf("the first step sent %v", got)
	}
	if d := chat.got[0].Tools[0].Description; !strings.Contains(d, "41 more") || !strings.Contains(d, "app 40, calendar 1") {
		t.Fatalf("the finder says %s", d)
	}
	if got := sent(1); !slices.Contains(got, "calendar_createEvent") || slices.Contains(got, "app_op7") {
		t.Fatalf("after finding, sent %v", got)
	}
	if got := sent(3); !slices.Contains(got, "app_op7") {
		t.Fatalf("a tool called by name was not sent: %v", got)
	}
	// What was sent stays as it was and where it was, and what was found
	// comes after it, marked: a model that bound its thinking to the tools
	// it began with refuses it when they change (defect 099-052)
	for step := 1; step < len(chat.got); step++ {
		before, now := chat.got[step-1].Tools, chat.got[step].Tools
		if len(now) < len(before) || !reflect.DeepEqual(now[:len(before)], before) {
			t.Fatalf("step %d changed the tools of the step before: %v, then %v", step, sent(step-1), sent(step))
		}
		for i, s := range now {
			if s.Found != (i >= 2) {
				t.Fatalf("step %d: %s has Found %v", step, s.Name, s.Found)
			}
		}
	}
	results := func(step int) chatservice.ToolResult {
		m := chat.got[step].Messages
		return m[len(m)-1].Results[0]
	}
	if got := results(1).Found; !slices.Contains(got, "calendar_createEvent") {
		t.Fatalf("the search's result names %v", got)
	}
	if got := string(results(3).Result); !strings.Contains(got, `"inputSchema"`) || !strings.Contains(got, `"required":["id"]`) {
		t.Fatalf("a wrong call of a tool the model has not seen is answered without its schema: %s", got)
	}
	if out.Reply != "done" || out.Calls[1].Status != StatusDone || out.Calls[2].Status != StatusFailed || !strings.Contains(out.Calls[0].Result, "calendar_createEvent") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestADeferredSpecIsKeptShortAsJSON(t *testing.T) {
	s := SpecOf(named("app.op", "An operation", "Does things."))
	s.Deferred = true
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "Does things") || strings.Contains(string(b), "properties") || !strings.Contains(string(b), `"deferred":true`) {
		t.Fatalf("kept %s", b)
	}
}

type recordingChat struct {
	chatservice.Service
	script []chatservice.CompleteResponse
	got    []chatservice.CompleteArgs
}

func (c *recordingChat) Complete(args chatservice.CompleteArgs) chatservice.CompleteResponse {
	c.got = append(c.got, args)
	return c.script[len(c.got)-1]
}
