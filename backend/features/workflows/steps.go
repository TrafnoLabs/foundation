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
	// Icon is how the canvas and the step picker mark it; a tool has none
	Icon string `json:"icon,omitempty"`
}

const (
	TriggerManual   = "trigger.manual"
	TriggerSchedule = "trigger.schedule"
	TriggerForm     = "trigger.form"
	TriggerCRM      = "trigger.crm"
	TriggerTask     = "trigger.task"
	// TriggerTicket starts a workflow for a support ticket (forge 60f-2).
	TriggerTicket   = "trigger.ticket"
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
	{ID: StepSet, Title: "Set fields", Icon: "edit_note", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"main"},
		Description: "Adds or replaces fields on each item: each field's value may use {{ }} over the item ($json) and earlier steps",
		Input:       json.RawMessage(`{"type":"object","properties":{"fields":{"type":"object","title":"Fields","description":"The fields to set, by name; values may hold {{ expressions }}"},"keepOnly":{"type":"boolean","title":"Keep only these","description":"Drop the item's other fields"}},"required":["fields"]}`)},
	{ID: StepFilter, Title: "Filter", Icon: "filter_alt", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"kept"},
		Description: "Keeps only the items whose condition is true, such as {{ $json.amount > 100 }}; the run stops here when none is left",
		Input:       json.RawMessage(`{"type":"object","properties":{"keep":{"type":"boolean","title":"Keep when","description":"A condition per item, such as {{ $json.country == \"FR\" }}"}},"required":["keep"]}`)},
	{ID: StepIf, Title: "IF", Icon: "call_split", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"true", "false"},
		Description: "Sends each item along true or false by its condition",
		Input:       json.RawMessage(`{"type":"object","properties":{"condition":{"type":"boolean","title":"Condition","description":"A condition per item, such as {{ $json.kind == \"quote\" }}"}},"required":["condition"]}`)},
	{ID: StepSwitch, Title: "Switch", Icon: "alt_route", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"otherwise"},
		Description: "Sends each item one of several ways, by the first case its value equals; an item no case takes goes to Otherwise",
		Input:       json.RawMessage(`{"type":"object","properties":{"value":{"title":"Value","type":"string","description":"What is compared with the cases, such as {{ $json.kind }}"},"cases":{"type":"array","title":"Cases","description":"The ways out. A case is what the value equals, such as quote, or a condition that is true, such as {{ $json.amount > 100 }}. Written as a list of texts they are outputs 1, 2 and so on in order; a case with a number of its own is {out, is}. Output 0 is Otherwise","items":{}}},"required":["cases"]}`)},
	{ID: StepMerge, Title: "Merge", Icon: "call_merge", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Brings branches back together: waits until every branch that is still running has reached it or ended, then goes on once with the items of all of them",
		Input:       json.RawMessage(`{"type":"object","properties":{"mode":{"type":"string","enum":["append","position","match"],"title":"Bring together","description":"append: all the items, one branch after another (the default); position: the first item of each branch becomes one item, then the second; match: items whose field is the same become one"},"match":{"type":"string","title":"Matching field","description":"For match: the field's name, such as email or company.id"},"onlyMatched":{"type":"boolean","title":"Only those that match","description":"For match: leave out items that match nothing"}}}`)},
	{ID: StepLoop, Title: "Loop over items", Icon: "repeat", App: "built-in", Effect: "none", Outputs: []string{"each", "done"},
		Description: "Runs the steps after For each once for each item, one after another, then goes on with everything they gave. Steps already run on every item they get: use a loop when the items must be done in turn, or a few at a time",
		Input:       json.RawMessage(`{"type":"object","properties":{"size":{"type":"number","title":"Items at a time","description":"How many items each round gets, 1 when left out"}}}`)},
	{ID: StepSort, Title: "Sort", Icon: "sort", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Puts the items in order",
		Input:       json.RawMessage(`{"type":"object","properties":{"by":{"type":"string","title":"Sort by","description":"A value of each item, such as {{ $json.amount }}"},"descending":{"type":"boolean","title":"Largest first","description":"From the largest, the latest or Z"}},"required":["by"]}`)},
	{ID: StepLimit, Title: "Limit", Icon: "vertical_align_top", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Keeps only the first items, or the last",
		Input:       json.RawMessage(`{"type":"object","properties":{"count":{"type":"number","title":"How many","description":"How many items to keep"},"keep":{"type":"string","enum":["first","last"],"title":"Keep the","description":"The first items (the default) or the last"}},"required":["count"]}`)},
	{ID: StepUnique, Title: "Remove duplicates", Icon: "filter_none", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Keeps the first of the items that are the same",
		Input:       json.RawMessage(`{"type":"object","properties":{"by":{"type":"string","title":"The same when","description":"A value of each item, such as {{ $json.email }}; the whole item when left out"}}}`)},
	{ID: StepSplit, Title: "Split out a list", Icon: "format_list_bulleted", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"main"},
		Description: "Makes an item of each entry of a list, such as an order's lines",
		Input:       json.RawMessage(`{"type":"object","properties":{"list":{"type":"array","title":"List","description":"The list, such as {{ $json.lines }}"},"as":{"type":"string","title":"Put it in the field","description":"The field that holds the entry; when left out the entry's own fields are the item"},"keep":{"type":"boolean","title":"Keep the other fields","description":"Also give each item the fields of the item the list was in"}},"required":["list"]}`)},
	{ID: StepCombine, Title: "Combine into one", Icon: "functions", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Makes one item of all of them: their list, how many there are, and the total, average, lowest and highest of a number",
		Input:       json.RawMessage(`{"type":"object","properties":{"collect":{"type":"string","title":"Collect","description":"A value of each item, such as {{ $json.name }}; the whole item when left out"},"as":{"type":"string","title":"Put the list in the field","description":"items when left out"},"add":{"type":"string","title":"Add up","description":"A number of each item, such as {{ $json.amount }}"}}}`)},
	{ID: StepCall, Title: "Run another workflow", Icon: "account_tree", App: "built-in", Effect: "none", PerItem: true, Outputs: []string{"main"},
		Description: "Runs another published workflow once for each item, whether that one is on or off, and waits for it: the items its last steps give go on from here, and this run fails if it fails. It runs with its own roles",
		Input:       json.RawMessage(`{"type":"object","properties":{"workflow":{"type":"string","format":"workflow","title":"Workflow","description":"One of the published workflows, by its id"},"data":{"type":"object","title":"Start it with","description":"Its trigger data, such as {\"email\": \"{{ $json.email }}\"}; the item itself when left out"},"noWait":{"type":"boolean","title":"Go on without waiting for it","description":"Its items go on at once, each with the id of its run in the field run"}},"required":["workflow"]}`)},
	{ID: StepDelay, Title: "Delay", Icon: "timer", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Waits before the next step, from a minute to 30 days; the run survives a restart while it waits",
		Input:       json.RawMessage(`{"type":"object","properties":{"minutes":{"type":"number","title":"Minutes","description":"How long to wait, 1 to 43200"}},"required":["minutes"]}`)},
	{ID: StepStop, Title: "Stop and fail", Icon: "block", App: "built-in", Effect: "none", Outputs: []string{},
		Description: "Ends the run as failed with a message",
		Input:       json.RawMessage(`{"type":"object","properties":{"message":{"type":"string","title":"Message","description":"Why the run failed"}}}`)},
	{ID: StepNoop, Title: "Do nothing", Icon: "more_horiz", App: "built-in", Effect: "none", Outputs: []string{"main"},
		Description: "Passes its items on unchanged, as a placeholder",
		Input:       json.RawMessage(`{"type":"object","properties":{}}`)},
}

// Triggers are the triggers a workflow may start from (forge 50a-1, the
// rest 50a-3). A trigger's parameters say what it listens to; publishing
// keeps its kind and key on the workflow for the sources' index.
var Triggers = []Step{
	{ID: TriggerManual, Title: "Run by hand", Icon: "play_circle", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when someone presses Run, or a tool or agent runs it, with the data it is given (the sample when none)",
		Input:       json.RawMessage(`{"type":"object","properties":{"sample":{"type":"object","title":"Sample data","description":"The data a test run starts with"}}}`)},
	{ID: TriggerSchedule, Title: "On a schedule", Icon: "event", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs every few minutes or hours, or daily or weekly at a time in a time zone; $trigger is {scheduledAt}",
		Input:       json.RawMessage(`{"type":"object","properties":{"every":{"type":"string","enum":["minutes","hours","daily","weekly"],"title":"Every","description":"How often"},"n":{"type":"number","title":"How many","description":"Every n minutes (5 to 1440) or hours (1 to 168)"},"at":{"type":"string","title":"At","description":"The time of day, HH:MM, for daily and weekly"},"weekday":{"type":"number","title":"Weekday","description":"0 Sunday to 6 Saturday, for weekly"},"zone":{"type":"string","title":"Time zone","description":"Such as Europe/Paris; UTC when left out"}},"required":["every"]}`)},
	{ID: TriggerForm, Title: "A form is submitted", Icon: "assignment", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when someone submits a form (the Forms app); $trigger is the submission: {id, form, answers, at}",
		Input:       json.RawMessage(`{"type":"object","properties":{"form":{"type":"string","title":"Form","description":"The form's id"}},"required":["form"]}`)},
	{ID: TriggerCRM, Title: "A CRM record changes", Icon: "contacts", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a CRM contact, company or deal is created or changed; $trigger is {event, id, record, old}",
		Input:       json.RawMessage(`{"type":"object","properties":{"entity":{"type":"string","enum":["crmContact","crmCompany","crmDeal"],"title":"Record","description":"Contacts, companies or deals"},"on":{"type":"string","enum":["created","updated","any"],"title":"When","description":"Created, changed, or either (the default)"}},"required":["entity"]}`)},
	{ID: TriggerTask, Title: "Something happens to a task", Icon: "task_alt", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a task (the Tasks app) is created, completed, moved to a status or given to somebody, or on its due date or some days before or after it, in one project or any. $trigger is {event, id, record, status: {id, name, category}, project: its project's name, assigned: the user ids it was given to, or on a due date all who do it}. A task waiting for its due date starts it once for each date it is given, at the time of day chosen",
		Input:       json.RawMessage(`{"type":"object","properties":{"on":{"type":"string","enum":["created","completed","moved","assigned","due"],"title":"When","description":"Created (the default), completed, moved to a status, assigned to somebody, or due: its due date"},"project":{"type":"string","title":"Project","description":"Only this project's tasks; any project when left out"},"status":{"type":"string","title":"Status, for moved","description":"Only when it goes to this status, by its name, such as Review; any status when left out"},"days":{"type":"integer","minimum":0,"title":"Days from the due date, for due","description":"0, the default, is the due date itself; 1 is the day before it"},"when":{"type":"string","enum":["before","after"],"title":"Before or after, for due","description":"Whether the days count before the due date (the default) or after it, for tasks that are late"},"at":{"type":"string","title":"Time of day, for due","description":"When it looks each day, HH:MM; 09:00 when left out"},"zone":{"type":"string","title":"Time zone, for due","description":"The time zone of that time and of what day it is, such as America/Chicago; UTC when left out"}}}`)},
	{ID: TriggerTicket, Title: "Something happens to a support ticket", Icon: "confirmation_number", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a ticket of the support desk (Support) is opened, is about to miss a response target, or is solved, for one team or any and from a priority up. $trigger is {event, id, record, team: its team's name, assignee: who has it, a user id, due: {for: first or solve, at, what: its first answer or its solution, left: such as 25 minutes} when a target is about to be missed}. A ticket in Spam starts none",
		Input:       json.RawMessage(`{"type":"object","properties":{"on":{"type":"string","enum":["opened","dueSoon","solved"],"title":"When","description":"Opened (the default), dueSoon: a response target is about to be missed, as long before as the targets say, or solved"},"team":{"type":"string","title":"Team","description":"Only this support team's tickets, by its id or its name; any team when left out"},"priority":{"type":"string","enum":["low","normal","high","urgent"],"title":"Priority, at least","description":"Only tickets of this priority or a higher one; any when left out"}}}`)},
	{ID: TriggerNexus, Title: "A message is posted", Icon: "chat", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when a message is posted in a channel that is not private (Messaging); $trigger is {id, record}",
		Input:       json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string","title":"Channel","description":"Only this channel's messages; any open channel when left out"}}}`)},
	{ID: TriggerWebhook, Title: "A webhook is called", Icon: "webhook", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs when another service POSTs to the workflow's address, /hooks/wf/<tenant>.<workflow>.<secret> (made when it is published; workflows.describe gives it); $trigger is {body, query, contentType}. An Idempotency-Key header makes a repeated call start one run",
		Input:       json.RawMessage(`{"type":"object","properties":{}}`)},
	{ID: TriggerSequence, Title: "A contact is enrolled in a sequence", Icon: "schedule_send", App: "trigger", Effect: "none", Outputs: []string{"main"},
		Description: "Runs once for each contact enrolled in a sales sequence (Go to market), and is cancelled when the contact leaves it (a reply, a meeting, an unsubscribe, by hand); $trigger is {enrollment, sequence, round, owner, email, contact}. Made by gtm.newSequence, which sets its sequence",
		Input:       json.RawMessage(`{"type":"object","properties":{"sequence":{"type":"string","title":"Sequence","description":"The sequence's id, the workflow's own"}},"required":["sequence"]}`)},
	{ID: TriggerRevenue, Title: "Subscription revenue moves", Icon: "payments", App: "trigger", Effect: "none", Outputs: []string{"main"},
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
