package workflows

import "encoding/json"

// Template is a built-in workflow a person starts from (forge 50b-3): its
// trigger with settings and a sample (so the next steps' variables show
// before anything has run) and a chain of steps, each following the one
// before it. Settings left empty, such as which form or project, are the
// ones the person fills in; publishing names them until they do.
type Template struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Apps are the apps whose tools or records it uses
	Apps    []string       `json:"apps"`
	Trigger TemplateStep   `json:"trigger"`
	Steps   []TemplateStep `json:"steps"`
	// Fill names the settings the person must fill in, as "<step name>: <field>"
	Fill []string `json:"fill"`
}

// TemplateStep is one step of a template. Output is which output of the
// step before it this one follows, by its index (0, the first, for most). Sample, on the
// trigger, is its items per output, as a tested step keeps them.
type TemplateStep struct {
	Name   string         `json:"name"`
	Action string         `json:"action"`
	Output int            `json:"output"`
	Params map[string]any `json:"params"`
	Sample [][]any        `json:"sample,omitempty"`
}

// Templates are the built-in templates, in the order the app lists them.
var Templates = []Template{
	{
		ID: "new-lead", Title: "New lead from a form",
		Description: "When someone submits a form, adds them as a CRM contact and makes a task to follow up with them",
		Apps:        []string{"forms", "crm", "tasks"},
		Trigger: TemplateStep{Name: "Form submitted", Action: TriggerForm, Params: map[string]any{"form": ""},
			Sample: [][]any{{map[string]any{"id": "sample", "form": "", "at": "2026-12-10T09:00:00Z",
				"answers": map[string]any{"name": "Ada Lovelace", "email": "ada@example.com", "company": "Analytical Engines", "message": "Could we see a demo next week?"}}}}},
		Steps: []TemplateStep{
			{Name: "Add the contact", Action: "crm.importContacts", Params: map[string]any{
				"rows": `{{ [{name: $trigger.answers.name, email: $trigger.answers.email, source: "form"}] }}`}},
			{Name: "Follow up", Action: "tasks.create", Params: map[string]any{
				"project":     "",
				"title":       "Follow up with {{ $trigger.answers.name }}",
				"description": "{{ $trigger.answers.email }} filled in the form: {{ $trigger.answers.message }}",
				"priority":    "high",
				"due":         "{{ $today }}"}},
		},
		Fill: []string{"Form submitted: form", "Follow up: project"},
	},
	{
		ID: "won-deal", Title: "Celebrate a won deal",
		Description: "When a CRM deal moves to a won stage, posts it in a channel so the team hears at once",
		Apps:        []string{"crm", "nexus"},
		Trigger: TemplateStep{Name: "Deal changed", Action: TriggerCRM, Params: map[string]any{"entity": "crmDeal", "on": "updated"},
			Sample: [][]any{{map[string]any{"event": "updated", "id": "sample",
				"record": map[string]any{"name": "Acme renewal", "stage": "won", "closeDate": "2026-12-10"},
				"stage":  map[string]any{"id": "won", "name": "Won", "category": "won"},
				"moved":  true, "won": true}}}},
		Steps: []TemplateStep{
			{Name: "Only won deals", Action: StepFilter, Params: map[string]any{"keep": "{{ $json.won }}"}},
			{Name: "Tell the team", Action: "nexus.post", Params: map[string]any{
				"channel": "",
				"text":    "🎉 **{{ $json.record.name }}** is won!"}},
		},
		Fill: []string{"Tell the team: channel"},
	},
	{
		ID: "weekly-summary", Title: "Weekly summary task",
		Description: "Every Monday at 9:00, makes a task to write the week's summary",
		Apps:        []string{"tasks"},
		Trigger: TemplateStep{Name: "Every Monday", Action: TriggerSchedule,
			Params: map[string]any{"every": "weekly", "weekday": 1, "at": "09:00", "zone": "UTC"},
			Sample: [][]any{{map[string]any{"scheduledAt": "2026-12-14T09:00:00Z"}}}},
		Steps: []TemplateStep{
			{Name: "Make the task", Action: "tasks.create", Params: map[string]any{
				"project":  "",
				"title":    "Write the summary for the week of {{ $today }}",
				"priority": "medium",
				"due":      "{{ $today }}"}},
		},
		Fill: []string{"Make the task: project"},
	},
	{
		ID: "failed-payment", Title: "Failed payment follow-up",
		Description: "When a customer's subscription payment fails, makes a task to reach out before the subscription lapses",
		Apps:        []string{"gtm", "billing", "tasks"},
		Trigger: TemplateStep{Name: "Payment failed", Action: TriggerRevenue, Params: map[string]any{"on": "pastDue"},
			Sample: [][]any{{map[string]any{"event": "pastDue", "id": "sample",
				"company":      map[string]any{"id": "acme", "name": "Acme"},
				"subscription": map[string]any{"name": "Acme · Pro", "status": "pastDue", "rate": "49.00", "interval": "month", "quantity": 3}}}}},
		Steps: []TemplateStep{
			{Name: "Reach out", Action: "tasks.create", Params: map[string]any{
				"project":     "",
				"title":       "Payment failed: reach out to {{ $trigger.company.name }}",
				"description": "{{ $trigger.subscription.name }} is past due. Ask them to update their card before it lapses.",
				"priority":    "high",
				"due":         "{{ $today }}"}},
		},
		Fill: []string{"Reach out: project"},
	},
	{
		ID: "win-back", Title: "Win back a churned customer",
		Description: "When a customer's last paying subscription ends, waits 30 days and makes a task to offer them a way back",
		Apps:        []string{"gtm", "billing", "tasks"},
		Trigger: TemplateStep{Name: "Customer churned", Action: TriggerRevenue, Params: map[string]any{"on": "churn"},
			Sample: [][]any{{map[string]any{"event": "churn", "id": "sample",
				"company":  map[string]any{"id": "acme", "name": "Acme"},
				"movement": map[string]any{"kind": "churn", "from": "147.00", "to": "0.00", "delta": "-147.00", "currency": "usd", "item": "Pro"}}}}},
		Steps: []TemplateStep{
			{Name: "Wait a month", Action: StepDelay, Params: map[string]any{"minutes": 43200}},
			{Name: "Offer a way back", Action: "tasks.create", Params: map[string]any{
				"project":     "",
				"title":       "Win back {{ $trigger.company.name }}",
				"description": "They left {{ $trigger.movement.item }} ({{ $trigger.movement.from }} {{ $trigger.movement.currency }} a month) 30 days ago. Offer them a way back.",
				"priority":    "medium",
				"due":         "{{ $today }}"}},
		},
		Fill: []string{"Offer a way back: project"},
	},
	{
		ID: "task-review", Title: "Say when a task is ready to review",
		Description: "When a task moves to the status Review, posts it in a channel so that somebody looks at it",
		Apps:        []string{"tasks", "nexus"},
		Trigger: TemplateStep{Name: "Moved to Review", Action: TriggerTask, Params: map[string]any{"on": "moved", "status": "Review", "project": ""},
			Sample: [][]any{{map[string]any{"event": "moved", "id": "sample", "project": "Website relaunch", "assigned": []any{"1"},
				"record": map[string]any{"title": "Write the home page", "due": "2026-12-11", "priority": "medium"},
				"status": map[string]any{"id": "sample", "name": "Review", "category": "doing"}}}}},
		Steps: []TemplateStep{
			{Name: "Tell the team", Action: "nexus.post", Params: map[string]any{
				"channel": "",
				"text":    "[{{ $trigger.record.title }}](workbench:taskItem/{{ $trigger.id }}) in {{ $trigger.project }} is ready to review"}},
		},
		Fill: []string{"Tell the team: channel"},
	},
	{
		ID: "task-due", Title: "Remind people the day before a task is due",
		Description: "The morning before a task is due, mentions the people who do it in a channel",
		Apps:        []string{"tasks", "nexus"},
		Trigger: TemplateStep{Name: "Due tomorrow", Action: TriggerTask, Params: map[string]any{"on": "due", "days": 1, "when": "before", "at": "09:00", "zone": "", "project": ""},
			Sample: [][]any{{map[string]any{"event": "due", "id": "sample", "project": "Website relaunch", "assigned": []any{"1"},
				"record": map[string]any{"title": "Write the home page", "due": "2026-12-11", "priority": "medium"},
				"status": map[string]any{"id": "sample", "name": "Doing", "category": "doing"}}}}},
		Steps: []TemplateStep{
			{Name: "Tell the team", Action: "nexus.post", Params: map[string]any{
				"channel":  "",
				"text":     "[{{ $trigger.record.title }}](workbench:taskItem/{{ $trigger.id }}) in {{ $trigger.project }} is due tomorrow",
				"mentions": "{{ $trigger.assigned }}"}},
		},
		Fill: []string{"Tell the team: channel"},
	},
	{
		ID: "task-late", Title: "Make a late task urgent",
		Description: "The day after a task was due and is still open, sets its priority to urgent",
		Apps:        []string{"tasks"},
		Trigger: TemplateStep{Name: "A day late", Action: TriggerTask, Params: map[string]any{"on": "due", "days": 1, "when": "after", "at": "09:00", "zone": "", "project": ""},
			Sample: [][]any{{map[string]any{"event": "due", "id": "sample", "project": "Website relaunch", "assigned": []any{"1"},
				"record": map[string]any{"title": "Write the home page", "due": "2026-12-11", "priority": "medium"},
				"status": map[string]any{"id": "sample", "name": "Doing", "category": "doing"}}}}},
		Steps: []TemplateStep{
			{Name: "Make it urgent", Action: "tasks.update", Params: map[string]any{
				"task":     "{{ $trigger.id }}",
				"priority": "urgent"}},
		},
		Fill: []string{},
	},
	{
		ID: "task-done", Title: "Say when a task is done",
		Description: "When a task is completed, posts it in a channel so that everyone knows",
		Apps:        []string{"tasks", "nexus"},
		Trigger: TemplateStep{Name: "Task completed", Action: TriggerTask, Params: map[string]any{"on": "completed", "project": ""},
			Sample: [][]any{{map[string]any{"event": "completed", "id": "sample", "project": "Website relaunch", "assigned": []any{"1"},
				"record": map[string]any{"title": "Write the home page", "due": "2026-12-11", "priority": "medium"},
				"status": map[string]any{"id": "sample", "name": "Done", "category": "done"}}}}},
		Steps: []TemplateStep{
			{Name: "Tell the team", Action: "nexus.post", Params: map[string]any{
				"channel": "",
				"text":    "✅ [{{ $trigger.record.title }}](workbench:taskItem/{{ $trigger.id }}) in {{ $trigger.project }} is done"}},
		},
		Fill: []string{"Tell the team: channel"},
	},
	{
		ID: "ticket-due", Title: "Tell a channel before a support target is missed",
		Description: "When a ticket's first answer or its solution is due soon, posts it in a channel and mentions whoever has it",
		Apps:        []string{"support", "nexus"},
		Trigger: TemplateStep{Name: "Due soon", Action: TriggerTicket, Params: map[string]any{"on": "dueSoon", "team": "", "priority": ""},
			Sample: [][]any{{map[string]any{"event": "dueSoon", "id": "sample", "team": "Orders", "assignee": "1", "due": map[string]any{"for": "first", "at": "2026-12-10T15:00:00Z", "what": "its first answer", "left": "25 minutes"},
				"record": map[string]any{"number": 42, "subject": "Charged twice", "requesterName": "Raj Patel", "priority": "urgent", "status": "open"}}}}},
		Steps: []TemplateStep{
			{Name: "Tell the desk", Action: "nexus.post", Params: map[string]any{
				"channel":  "",
				"text":     "[Ticket #{{ $trigger.record.number }}](workbench:supTicket/{{ $trigger.id }}), {{ $trigger.record.subject }}, needs {{ $trigger.due.what }} in {{ $trigger.due.left }}",
				"mentions": `{{ $trigger.assignee == "" ? [] : [$trigger.assignee] }}`}},
		},
		Fill: []string{"Tell the desk: channel"},
	},
	{
		ID: "ticket-urgent", Title: "Tell a channel about an urgent ticket",
		Description: "When an urgent support ticket is opened, posts it in a channel so that somebody takes it",
		Apps:        []string{"support", "nexus"},
		Trigger: TemplateStep{Name: "Urgent ticket", Action: TriggerTicket, Params: map[string]any{"on": "opened", "team": "", "priority": "urgent"},
			Sample: [][]any{{map[string]any{"event": "opened", "id": "sample", "team": "Orders", "assignee": "",
				"record": map[string]any{"number": 42, "subject": "Charged twice", "requesterName": "Raj Patel", "priority": "urgent", "status": "open"}}}}},
		Steps: []TemplateStep{
			{Name: "Tell the desk", Action: "nexus.post", Params: map[string]any{
				"channel": "",
				"text":    "Urgent: [ticket #{{ $trigger.record.number }}](workbench:supTicket/{{ $trigger.id }}) from {{ $trigger.record.requesterName }}, {{ $trigger.record.subject }}"}},
		},
		Fill: []string{"Tell the desk: channel"},
	},
}

// TemplateList is Templates as plain JSON values, for graphs.
func TemplateList() []any {
	b, _ := json.Marshal(Templates)
	var out []any
	_ = json.Unmarshal(b, &out)
	return out
}
