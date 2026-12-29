package uicomponents

// mui.timeline (forge 47a) is kept in its own file, appended to specs, so
// parallel work on other primitives does not touch the same lines.
func init() {
	specs = append(specs, spec{id: "mui.timeline", title: "Timeline", category: "Collection",
		tags: []string{"timeline", "gantt", "schedule", "roadmap", "dependencies", "milestones", "dates", "projects", "tasks", "drag"},
		description: "Records as bars on a time scale: any entity type with a start (and an end or a duration) is a timeline, such as tasks, deals or campaigns. " +
			"rows are records (bind a records.find page); startField names the start (a date or a time), endField the end (a date-only end is inclusive) or durationField a length in minutes; milestoneField a boolean that draws a diamond (on its end when it has one, such as a task's due; a row with only a date end is a day at it). " +
			"groupField puts rows in collapsible lanes (a project, an assignee). Finish-to-start arrows come from links [{from, to, kind: fs, lagDays}] or from linkField, a relation naming the records a row follows (blockedBy); an arrow whose target starts too early is red. " +
			"Inside a prefab, give entity (with where, filter, sort, expand) in place of rows and the server holds a window of the records as mui.virtualGrid does, so a project of thousands of tasks loads only what is near the screen: its lanes come from a count per group field value (sorted by the group, then the start), the scale from the earliest start and latest end; a windowed timeline's group field must hold one value. " +
			"zoom is day, week, month or quarter (the person may change it, sending zoom); a red line marks today. Rows are windowed, so thousands scroll smoothly. " +
			"Drags are reported, never applied: moving a bar sends move {id, start, end, alt} (alt when the person held Alt, to move only that bar), dragging its right end sends resize {id, end}, dragging from the dot at its end onto another bar sends link {from, to}, and Delete on a selected arrow sends unlink {from, to}; the blueprint decides what each means. " +
			"A moved bar stays where it was dropped until its record changes (or 5 s pass, then it goes back), so the later change wins on every screen. Dates go back as dates, times as RFC 3339 times in UTC.",
		props: `"rows":{"type":"array","description":"The records to draw; a records.find page is taken as its records","items":{"type":"object"}},` +
			`"entity":{"type":"string","description":"An entity type whose records it shows through a window, in place of rows (inside a prefab only)"},"where":{"type":"object","description":"With entity: field values the records must have"},"filter":{"type":"object","description":"With entity: a records filter"},"sort":{"type":"array","description":"With entity: the order, the group field then the start when left out","items":{"type":"object","properties":{"field":{"type":"string"},"desc":{"type":"boolean"}}}},"expand":{"type":"array","items":{"type":"string"},"description":"With entity: relations to expand, such as the group field, whose title then labels its lane"},"pageSize":{"type":"integer","description":"With entity: records per page of the window"},` +
			`"count":{"type":"integer","description":"Set by the server: every record"},"offset":{"type":"integer","description":"Set by the server"},"ids":{"type":"array","description":"Set by the server"},"loading":{"type":"boolean","description":"Set by the server"},"lanes":{"type":"array","description":"Set by the server: each lane's group value and count, in order","items":{"type":"object"}},"spanFrom":{"type":"string","description":"Set by the server: the earliest start"},"spanTo":{"type":"string","description":"Set by the server: the latest end"},` +
			`"startField":{"type":"string","description":"The field holding a row's start, a date or a time; rows without one are left out"},` +
			`"endField":{"type":"string","description":"The field holding its end; a date-only end is inclusive"},` +
			`"durationField":{"type":"string","description":"A number of minutes it lasts, read when there is no end"},` +
			`"milestoneField":{"type":"string","description":"A boolean field: true draws the row as a milestone diamond at its end, else its start"},` +
			`"highlight":{"type":"array","items":{"type":"string"},"description":"Record ids drawn in highlightColor, such as a critical path"},"highlightColor":{"type":"string","description":"A theme palette name or CSS colour for highlight, warning when left out"},` +
			`"groupField":{"type":"string","description":"The field whose value puts rows in lanes (a relation shows its title)"},` +
			`"labelField":{"type":"string","description":"The field a row is labelled with, title when left out"},` +
			`"colorField":{"type":"string","description":"A field whose value is a theme palette name (primary, success, warning…) or a CSS colour"},` +
			`"links":{"type":"array","description":"Finish-to-start links: {from, to, kind, lagDays}; kind fs (the only one drawn) when left out","items":{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"kind":{"type":"string","enum":["fs"]},"lagDays":{"type":"number"}}}},` +
			`"linkField":{"type":"string","description":"A relation field naming the rows a row follows, such as blockedBy"},` +
			`"zoom":{"type":"string","enum":["day","week","month","quarter"],"description":"week when left out"},` +
			`"today":{"type":"string","description":"The day the today line is drawn on, a date or time; now when left out"},` +
			`"workingDays":{"type":"array","items":{"type":"integer"},"description":"Weekday numbers (0 Sunday) shaded as working; Monday to Friday when left out"},` +
			`"collapsed":{"type":"array","items":{"type":"string"},"description":"Lanes shown collapsed at first, by their label"},` +
			`"labelWidth":{"type":"number","description":"Pixels of the label column, 220 when left out"},` +
			`"height":{"type":"number","description":"Pixels; fills its box when left out"},` +
			`"readOnly":{"type":"boolean","description":"Bars cannot be dragged or linked"},` +
			`"label":{"type":"string","description":"Its accessible name, Timeline when left out"},` + sx,
		required: `"startField"`,
		events: ev("move", "A bar was dragged along the scale: payload {id, start, end, alt, milestone, seq}, alt when Alt was held, milestone when it is one, seq the record's _seq as drawn (for expect)",
			"resize", "A bar's end was dragged: payload {id, end, seq}",
			"link", "A link was drawn from one bar's end onto another: payload {from, to}",
			"unlink", "An arrow was selected and Delete pressed: payload {from, to}",
			"open", "A bar or a row's label was clicked: payload {id}",
			"zoom", "The person changed the zoom: payload {zoom}",
			"window", "With entity: the record indexes shown, {first, last}; handled by the server"),
		example: `{"type":"mui.timeline","key":"timeline","props":{"startField":"start","endField":"due","milestoneField":"milestone","groupField":"project","linkField":"blockedBy","zoom":"week"},"bind":{"rows":"query:tasks.records"},"on":{"move":{"handler":"onMove","payload":{"id":"event.id","start":"event.start","end":"event.end","alt":"event.alt"}},"open":{"handler":"onOpen","payload":{"id":"event.id"}}}}`,
	})
}
