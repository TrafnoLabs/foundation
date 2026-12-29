package uicomponents

// The monitoring pages' primitives (forge 72c-1): thin luminous lines on the
// theme's own background, in their own file so parallel work on other
// primitives does not touch the same lines.

const stateEnum = `"enum":["fine","slow","down","noNews"]`

const unitProp = `"unit":{"type":"string","enum":["count","rate","seconds","bytes","bytesRate","share","usd"],"description":"What the figures are, for the axis and the words: rate is a second, share is 0 to 1 shown as a percentage; count when left out"},`

func init() {
	specs = append(specs, spec{id: "mui.panel", title: "Panel", category: "Layout",
		tags: []string{"box", "card", "frame", "section", "outline", "monitoring", "dashboard"},
		description: "A box drawn as a thin luminous outline with cut corners, its title set into the top edge (forge 72c-1), for the parts of a dashboard or a monitoring page. " +
			"state colours the outline and is said in words beside the title: fine is the plain cyan frame, slow is amber (Attention), down is red, noNews is grey and broken. Slot actions holds small buttons at its top right. With an open handler the whole panel is a button.",
		props: `"title":{"type":"string","description":"Its name, short, drawn in spaced capitals"},"icon":{"type":"string","description":"A Material icon name before the title"},` +
			`"caption":{"type":"string","description":"A quiet line under the title"},"state":{"type":"string",` + stateEnum + `,"description":"How what it shows is; plain when left out"},` +
			`"word":{"type":"string","description":"Said beside the title in place of the state's own word, when the state is not fine"},"height":{"type":"number","description":"Pixels; as tall as its row when left out"},"size":{"type":"integer","minimum":1,"maximum":12,"description":"Its share of the row in a mui.grid"},` + sx,
		children: true, slots: []string{"actions"},
		events:  ev("open", "The panel was clicked, or chosen with Enter"),
		example: `{"type":"mui.panel","key":"cpu","props":{"title":"Processor","icon":"memory"},"children":[{"type":"mui.text","key":"t","props":{"text":"12%"}}]}`,
	}, spec{id: "mui.gauge", title: "Gauge", category: "Display",
		tags: []string{"meter", "ring", "share", "limit", "usage", "disk", "memory", "monitoring"},
		description: "How much of something that can run out is used (a disk, memory, an allowance), as a ring of segments with its limit marked and the number in its middle (forge 72c-1). " +
			"At or past limit it turns amber and says Attention. Leave value out, or null, when it is not known. For a number that has no end use mui.metric.",
		props: `"value":{"description":"How much is used, from 0 to max"},"max":{"type":"number","description":"All there is; 1 when left out"},` +
			`"limit":{"description":"From where it needs attention, on the same scale"},"text":{"type":"string","description":"The words in its middle; value in its unit when left out"},` + unitProp +
			`"label":{"type":"string","description":"What it is a share of, one word or two"},"caption":{"type":"string","description":"A line under it, such as 41 of 64 GB"},` +
			`"state":{"type":"string",` + stateEnum + `,"description":"Overrides the state read from limit"},"size":{"type":"number","description":"Its width in pixels; 148 when left out"},` + sx,
		required: `"label"`,
		example:  `{"type":"mui.gauge","key":"disk","props":{"label":"Disk","value":0.62,"limit":0.8,"text":"62%","caption":"40 of 64 GB"}}`,
	}, spec{id: "mui.busMap", title: "Bus map", category: "Display",
		tags: []string{"map", "diagram", "nats", "live", "health", "status", "monitoring", "infrastructure", "messages"},
		description: "A deployment as it is joined, live (forge 72c-1): its message bus a glowing line, the parts on it as boxes above and below, each with a line to the bus along which pulses travel at the rate measured, and lines straight between two parts that do not talk over the bus. " +
			"A part that is down is dark with a red outline and its line broken. Bind bus, nodes and links to the monitoring.health query. For one machine's containers and the work on them use mui.busDiagram. Clicking a part sends select {id}.",
		props: `"bus":{"type":"object","description":"The bus itself: {id, label, caption, icon, tone, word}"},` +
			`"nodes":{"type":"array","description":"The parts","items":{"type":"object","properties":{"id":{"type":"string"},"label":{"type":"string"},"caption":{"type":"string","description":"One line, such as 14 requests a second"},"more":{"type":"string","description":"A second line, such as 2 ms average response"},"icon":{"type":"string"},` +
			`"side":{"type":"string","enum":["front","top","under","bottom","side"],"description":"Where it is: top and bottom are joined to the bus, front and under stand beside top and are joined only by links, side is reached by every part beside the bus (Vault)"},` +
			`"tone":{"type":"string","enum":["default","info","success","warning","error"]},"word":{"type":"string","description":"Its state in words: Fine, Attention, Down, No news"},"rate":{"type":"number","description":"Messages a second between it and the bus"}}}},` +
			`"links":{"type":"array","description":"What passes straight between two parts: {from, to, rate}","items":{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"rate":{"type":"number"}}}},` +
			`"height":{"type":"number","description":"Pixels it is at least, where it is wide enough to be drawn across; as tall as it needs when left out"},"label":{"type":"string","description":"Its accessible name"},` + sx,
		required: `"nodes"`,
		events:   ev("select", "A part was clicked: payload {id}"),
		example:  `{"type":"mui.busMap","key":"map","props":{"bus":{"id":"nats","label":"NATS","caption":"120 messages/s"},"nodes":[{"id":"axiom","label":"Axiom","side":"top","rate":90},{"id":"machines","label":"Machines","side":"bottom","rate":2}]}}`,
	}, spec{id: "chart.states", title: "State strip", category: "Display",
		tags:        []string{"uptime", "history", "status", "strip", "health", "monitoring"},
		description: "How something was over a stretch of time, a bar per moment, oldest first (forge 72c-1), such as a service's last hour. What is worse is taller as well as another colour. When there is no room for every moment, a bar shows the worst of those it stands for.",
		props: `"states":{"type":"array","description":"fine, slow, down or noNews per moment; anything else is a moment before it was known","items":{}},` +
			`"height":{"type":"number","description":"Pixels; 18 when left out"},"label":{"type":"string","description":"Whose states these are, for its accessible name"},` + sx,
		required: `"states"`,
		example:  `{"type":"chart.states","key":"hour","props":{"label":"Last hour","states":["fine","fine","slow","down","fine"]}}`,
	}, spec{id: "chart.timeSeries", title: "Time series", category: "Display",
		tags: []string{"chart", "graph", "line", "area", "stacked", "time", "monitoring", "metrics", "history"},
		description: "Figures over time as lines, or stacked areas, up to 50 of them (forge 72c-1). Every chart of a page shares one crosshair; dragging over a stretch sends zoom {range, from, to}; missing figures are gaps, never drawn across. " +
			"Bind series to a panel of the monitoring.range query (query:figures.panels.cpu.series) and from, to, step and marks to the same query. For bars or shares by group use mui.chart.",
		props: `"series":{"type":"array","description":"The lines: {key, label, points: [[Unix seconds, value]]}","items":{"type":"object","properties":{"key":{"type":"string"},"label":{"type":"string"},"points":{"type":"array"}}}},` +
			`"before":{"type":"array","description":"The same lines a day or a week earlier, by the same keys (panels.<key>.before), drawn thin and dashed under them (forge 72c-2)","items":{}},"beforeLabel":{"type":"string","description":"What they are, such as the day before"},` +
			`"from":{"type":"number","description":"Unix seconds at its left edge"},"to":{"type":"number","description":"Unix seconds at its right edge"},"step":{"type":"number","description":"Seconds between two figures; a longer silence is a gap"},` + unitProp +
			`"stacked":{"type":"boolean","description":"Lines lie on each other, for parts of a whole"},"max":{"type":"number","description":"The axis goes at least this far, such as 1 for a share"},` +
			`"limit":{"description":"From where the figures need attention, drawn as an amber band when they come near it"},` +
			`"marks":{"type":"array","description":"Moments marked along the top, such as a release: {at, label}","items":{"type":"object","properties":{"at":{"type":"number"},"kind":{"type":"string"},"label":{"type":"string"}}}},` +
			`"problem":{"description":"Why it has no figures, drawn in its place: a text or {message, position}"},"away":{"type":"string","description":"Why there are no figures at all"},"empty":{"type":"string","description":"What it says when there are none"},` +
			`"legend":{"type":"boolean","description":"Names the lines under the chart, on by default for two or more"},"table":{"type":"boolean","description":"Offers the figures as a table, on by default"},` +
			`"height":{"type":"number","description":"The plot's height in pixels; 200 when left out"},"label":{"type":"string","description":"Its accessible name"},` + sx,
		required: `"series"`,
		events:   ev("zoom", "A stretch of time was dragged over: payload {range: from-to, from, to} in Unix seconds"),
		example:  `{"type":"chart.timeSeries","key":"cpu","props":{"label":"Processor","unit":"share","from":1766400000,"to":1766400045,"step":15,"series":[{"key":"cpu","label":"Processor","points":[[1766400000,0.12],[1766400015,0.14],[1766400030,0.11]]}]}}`,
	}, spec{id: "figures.question", title: "Question of the figures", category: "Input",
		tags: []string{"metric", "metrics", "query", "expression", "metricsql", "logsql", "chart", "monitoring", "explore"},
		description: "What a chart of the deployment's figures asks, picked instead of typed (forge 72c-2): a metric by what it says, how it is read (each second, the slowest 5%), a line for each value of its labels, and which of them are meant; or a LogsQL query ending in stats. The expression is shown and can be written by hand. " +
			"Bind metrics to the monitoring.metrics query and value to the question; change sends the whole new one, whose expr, logs, legend and before are a panel of monitoring.range. Slot actions holds what belongs beside it.",
		props: `"value":{"description":"The question: {expr, logs, legend, unit, before, stacked, title}; nothing asked yet when empty"},` +
			`"metrics":{"type":"array","description":"What there is to choose from: monitoring.metrics' metrics","items":{}},` +
			`"problem":{"description":"Why the expression cannot be read, {message, position}: its panel's problem"},` + sx,
		required: `"metrics"`, slots: []string{"actions"},
		events:  ev("change", "Something else is asked: payload {question: {expr, logs, legend, unit, before, stacked, title}}"),
		example: `{"type":"figures.question","key":"ask","props":{"metrics":[{"name":"axiom_command_total","help":"Commands decided.","kind":"counter","labels":["command"]}],"value":{"expr":"sum(rate(axiom_command_total[$every]))","unit":"rate"}}}`,
	})
}
