package workflows

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/tools"
)

// Step is one kind of step a workflow's node may run: a built-in (wf.*),
// a trigger (trigger.*) or a server tool by name, with the input schema
// its parameters fill and the outputs its items leave by.
type Step struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// App is who offers it: "built-in", "trigger", or an installed app's id
	App     string          `json:"app"`
	Effect  string          `json:"effect"`
	Input   json.RawMessage `json:"input"`
	Outputs []string        `json:"outputs"`
	// PerItem is whether it runs once per input item (tools, set, IF), else
	// once for all of them (filter keeps or drops each, delay waits once)
	PerItem bool `json:"perItem"`
}

const (
	TriggerManual   = "trigger.manual"
	TriggerSchedule = "trigger.schedule"
	TriggerForm     = "trigger.form"
	TriggerCRM      = "trigger.crm"
	TriggerTask     = "trigger.task"
	TriggerNexus    = "trigger.nexus"
	TriggerWebhook  = "trigger.webhook"
	// TriggerSequence starts a sales sequence's workflow once for each
	// contact enrolled in it (forge 62e-1, the gtm app's gtmEnrollment).
	TriggerSequence = "trigger.sequence"
	// TriggerRevenue starts a workflow when subscription revenue moves
	// (forge 62i-2): an MRR movement, or a subscription turning pastDue. Since
	// forge 88k-8 a free trial's start, cancel, last three days and unpaid end. Since
	// forge 88k-8 a free trial's start, cancel, last three days and unpaid end.
	TriggerRevenue = "trigger.revenue"
	StepFilter     = "wf.filter"
	StepSet        = "wf.set"
	StepIf         = "wf.if"
	StepDelay      = "wf.delay"
	StepStop       = "wf.stop"
	StepNoop       = "wf.noop"
)

// Builtins are the built-in steps (forge 50a-1). The engine's runStep
// graph runs them; every other step id is a tool.
var Builtins = []Step{
	{ID: StepSet, Title: "Set fields", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"main"},
		Description: "Adds or replaces fields on each item: each field's value may use {{ }} over the item ($json) and earlier steps",
		Input:       json.RawMessage(`{"type":"object","properties":{"fields":{"type":"object","title":"Fields","description":"The fields to set, by name; values may hold {{ expressions }}"},"keepOnly":{"type":"boolean","title":"Keep only these","description":"Drop the item's other fields"}},"required":["fields"]}`)},
	{ID: StepFilter, Title: "Filter", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"kept"},
		Description: "Keeps only the items whose condition is true, such as {{ $json.amount > 100 }}; the run stops here when none is left",
		Input:       json.RawMessage(`{"type":"object","properties":{"keep":{"type":"boolean","title":"Keep when","description":"A condition per item, such as {{ $json.country == \"FR\" }}"}},"required":["keep"]}`)},
	{ID: StepIf, Title: "IF", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"true", "false"},
		Description: "Sends each item along true or false by its condition",
		Input:       json.RawMessage(`{"type":"object","properties":{"condition":{"type":"boolean","title":"Condition","description":"A condition per item, such as {{ $json.kind == \"quote\" }}"}},"required":["condition"]}`)},
	{ID: StepDelay, Title: "Delay", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Waits before the next step, from a minute to 30 days; the run survives a restart while it waits",
		Input:       json.RawMessage(`{"type":"object","properties":{"minutes":{"type":"number","title":"Minutes","description":"How long to wait, 1 to 43200"}},"required":["minutes"]}`)},
	{ID: StepStop, Title: "Stop and fail", App: "built-in", Effect: "none", Outputs: []string{},
		Description: "Ends the run as failed with a message",
		Input:       json.RawMessage(`{"type":"object","properties":{"message":{"type":"string","title":"Message","description":"Why the run failed"}}}`)},
	{ID: StepNoop, Title: "Do nothing", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Passes its items on unchanged, as a placeholder",
		Input:       json.RawMessage(`{"type":"object","properties":{}}`)},
}

// Triggers are the triggers a workflow may start from (forge 50a-1, the
// rest 50a-3). A trigger's parameters say what it listens to; publishing
// keeps its kind and key on the workflow for the sources' index.
var Triggers = []Step{
	{ID: TriggerManual, Title: "Run by hand", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when someone presses Run, or a tool or agent runs it, with the data it is given (the sample when none)",
		Input:       json.RawMessage(`{"type":"object","properties":{"sample":{"type":"object","title":"Sample data","description":"The data a test run starts with"}}}`)},
	{ID: TriggerSchedule, Title: "On a schedule", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs every few minutes or hours, or daily or weekly at a time in a time zone; $trigger is {scheduledAt}",
		Input:       json.RawMessage(`{"type":"object","properties":{"every":{"type":"string","enum":["minutes","hours","daily","weekly"],"title":"Every","description":"How often"},"n":{"type":"number","title":"How many","description":"Every n minutes (5 to 1440) or hours (1 to 168)"},"at":{"type":"string","title":"At","description":"The time of day, HH:MM, for daily and weekly"},"weekday":{"type":"number","title":"Weekday","description":"0 Sunday to 6 Saturday, for weekly"},"zone":{"type":"string","title":"Time zone","description":"Such as Europe/Paris; UTC when left out"}},"required":["every"]}`)},
	{ID: TriggerForm, Title: "A form is submitted", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when someone submits a form (the Forms app); $trigger is the submission: {id, form, answers, at}",
		Input:       json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","title":"Form","description":"The form's id"}},"required":["form"]}`)},
	{ID: TriggerCRM, Title: "A CRM record changes", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a CRM contact, company or deal is created or changed; $trigger is {event, id, record, old}",
		Input:       json.RawMessage(`{"type":"object","properties":{"entity":{"type":"string","enum":["crmContact","crmCompany","crmDeal"],"title":"Record","description":"Contacts, companies or deals"},"on":{"type":"string","enum":["created","updated","any"],"title":"When","description":"Created, changed, or either (the default)"}},"required":["entity"]}`)},
	{ID: TriggerTask, Title: "Something happens to a task", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a task (the Tasks app) is created, completed, moved to a status or given to somebody, or on its due date or some days before or after it, in one project or any. $trigger is {event, id, record, status: {id, name, category}, project: its project's name, assigned: the user ids it was given to, or on a due date all who do it}. A task waiting for its due date starts it once for each date it is given, at the time of day chosen",
		Input:       json.RawMessage(`{"type":"object","properties":{"on":{"type":"string","enum":["created","completed","moved","assigned","due"],"title":"When","description":"Created (the default), completed, moved to a status, assigned to somebody, or due: its due date"},"project":{"type":"string","title":"Project","description":"Only this project's tasks; any project when left out"},"status":{"type":"string","title":"Status, for moved","description":"Only when it goes to this status, by its name, such as Review; any status when left out"},"days":{"type":"integer","minimum":0,"title":"Days from the due date, for due","description":"0, the default, is the due date itself; 1 is the day before it"},"when":{"type":"string","enum":["before","after"],"title":"Before or after, for due","description":"Whether the days count before the due date (the default) or after it, for tasks that are late"},"at":{"type":"string","title":"Time of day, for due","description":"When it looks each day, HH:MM; 09:00 when left out"},"zone":{"type":"string","title":"Time zone, for due","description":"The time zone of that time and of what day it is, such as America/Chicago; UTC when left out"}}}`)},
	{ID: TriggerNexus, Title: "A message is posted", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a message is posted in a channel that is not private (Messaging); $trigger is {id, record}",
		Input:       json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string","title":"Channel","description":"Only this channel's messages; any open channel when left out"}}}`)},
	{ID: TriggerWebhook, Title: "A webhook is called", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when another service POSTs to the workflow's address, /hooks/wf/<tenant>.<workflow>.<secret> (made when it is published; workflows.describe gives it); $trigger is {body, query, contentType}. An Idempotency-Key header makes a repeated call start one run",
		Input:       json.RawMessage(`{"type":"object","properties":{}}`)},
	{ID: TriggerSequence, Title: "A contact is enrolled in a sequence", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs once for each contact enrolled in a sales sequence (Go to market), and is cancelled when the contact leaves it (a reply, a meeting, an unsubscribe, by hand); $trigger is {enrollment, sequence, round, owner, email, contact}. Made by gtm.newSequence, which sets its sequence",
		Input:       json.RawMessage(`{"type":"object","properties":{"sequence":{"type":"string","title":"Sequence","description":"The sequence's id, the workflow's own"}},"required":["sequence"]}`)},
	{ID: TriggerRevenue, Title: "Subscription revenue moves", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a subscription's monthly revenue moves (Go to market with Billing: new, expansion, contraction, churn, reactivation) a subscription's payment fails (pastDue), or a free trial starts (trialStarted), is canceled (trialCanceled), has three days left and will go on (trialEnding) or ends unpaid (trialLost); $trigger is {event, id, company: {id, name}, movement} for a movement (its from, to, delta, currency, item), {event, id, company, subscription} for pastDue, and {event, id, company, trial} for a trial (its name, startedAt, endsAt, canceled, monthly, interval, currency)",
		Input:       json.RawMessage(`{"type":"object","properties":{"on":{"type":"string","enum":["new","expansion","contraction","churn","reactivation","pastDue","trialStarted","trialCanceled","trialEnding","trialLost","any"],"title":"When","description":"Which movement, a failed payment (pastDue), a free trial started, canceled, three days from its end (trialEnding) or ended unpaid (trialLost), or any movement or failed payment (any, the default; a trial is asked for by name)"}}}`)},
}

// skipped are tool families a workflow step never runs: building apps,
// definitions, access and the developer's own tools.
var skipped = []string{"forge.", "bp.", "prefab.", "entity.", "app.", "ops.", "sandbox.", "workspace.", "connection.", "job.", "chat.", "infra.", "workflows."}

// Catalog is the built-ins followed by the server tools the caller may run
// from a workflow: installed apps' tools and record writes, by app then
// title.
func Catalog(available []tools.Tool) []Step {
	out := append([]Step{}, Builtins...)
	var ts []Step
	for _, t := range available {
		if t.Client() || t.Effect == tools.EffectUI || skip(t.ID) {
			continue
		}
		app := ""
		if a, ok := strings.CutPrefix(t.Source, "app:"); ok {
			app = a
		} else if strings.HasPrefix(t.ID, "record.") {
			app = "records"
		} else {
			continue
		}
		input := t.Input
		if len(input) == 0 {
			input = json.RawMessage(`{"type":"object"}`)
		}
		title := t.Title
		if title == "" {
			title = t.ID
		}
		ts = append(ts, Step{ID: t.ID, Title: title, Description: t.Description, App: app, Effect: string(t.Effect), Input: input, Outputs: []string{"main"}, PerItem: true})
	}
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].App != ts[j].App {
			return ts[i].App < ts[j].App
		}
		return ts[i].Title < ts[j].Title
	})
	return append(out, ts...)
}

func skip(id string) bool {
	for _, p := range skipped {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// Builtin finds a built-in step or a trigger by id.
func Builtin(id string) (Step, bool) {
	for _, s := range append(append([]Step{}, Builtins...), Triggers...) {
		if s.ID == id {
			return s, true
		}
	}
	return Step{}, false
}
