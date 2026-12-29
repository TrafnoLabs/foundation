package uicomponents

// mui.busDiagram and mui.collapse (forge 23e-5b) are kept in their own file,
// appended to specs, so parallel work on other primitives does not touch the
// same lines.
func init() {
	specs = append(specs, spec{id: "mui.busDiagram", title: "Bus diagram", category: "Display",
		tags: []string{"diagram", "machines", "network", "bridge", "containers", "status", "progress", "infrastructure"},
		description: "A frame (such as a machine) holding boxes joined to one line (such as the network bridge its containers share), each box tinted by its tone and pulsing while active. " +
			"title and caption label the frame, tone tints its border and active pulses it; line labels the line. nodes are the boxes, left to right in the order given: {id, label, caption, tone, progress, active, icon}, " +
			"tone one of default, info, success, warning, error (the theme's colours), progress 0 to 100 drawn as a bar along the box's foot, active making it pulse. Clicking a box sends select {id}. " +
			"It draws what it is given and keeps nothing: bind nodes to an expression over records (a run's machines), so every change shows at once.",
		props: `"title":{"type":"string","description":"The frame's name, such as the host"},"caption":{"type":"string","description":"A second line under the title"},` +
			`"tone":{"type":"string","enum":["default","info","success","warning","error"],"description":"The frame's colour"},"active":{"type":"boolean","description":"The frame pulses"},` +
			`"line":{"type":"string","description":"The line's label, such as the bridge's name and network; no line is drawn without nodes"},` +
			`"nodes":{"type":"array","description":"The boxes on the line, left to right","items":{"type":"object","properties":{"id":{"type":"string"},"label":{"type":"string"},"caption":{"type":"string","description":"A second line, such as its phase"},"tone":{"type":"string","enum":["default","info","success","warning","error"]},"progress":{"type":"number","minimum":0,"maximum":100},"active":{"type":"boolean","description":"Pulses while true"},"icon":{"type":"string","description":"A Material icon name drawn before the label"}}}},` +
			`"selected":{"type":"string","description":"The id of the box drawn selected"},"height":{"type":"number","description":"Pixels it is at least; as tall as its content when left out"},` +
			`"label":{"type":"string","description":"Its accessible name, Diagram when left out"},` + sx,
		events:  ev("select", "A box was clicked (or chosen with Enter): payload {id}"),
		example: `{"type":"mui.busDiagram","key":"host","props":{"title":"westus2-main-1","line":"lxdbr0 10.10.0.0/24","nodes":[{"id":"vault","label":"vault","caption":"upgrading","tone":"info","progress":40,"active":true},{"id":"nats","label":"nats","caption":"done","tone":"success","progress":100}]}}`,
	}, spec{id: "mui.collapse", title: "Collapse", category: "Layout",
		tags: []string{"details", "disclosure", "accordion", "expand", "fold", "output"},
		description: "Its children folded behind a summary line the reader clicks to open or close, such as a script's raw output under its card. Closed, its children are not drawn. " +
			"Open or closed is the reader's own, kept in the browser; open sets how it starts. text is drawn preformatted in a monospace block, for output lines.",
		props: `"summary":{"type":"string","description":"The line shown while closed and above the children while open"},"open":{"type":"boolean","description":"Open at first; closed when left out"},` +
			`"text":{"type":"string","description":"Text drawn as it is, in a monospace block that scrolls (lines of output), before the children"},` + sx,
		required: `"summary"`, children: true,
		events:  ev("toggle", "The reader opened or closed it: payload {open}"),
		example: `{"type":"mui.collapse","key":"output","props":{"summary":"Output"},"children":[{"type":"mui.text","key":"t","props":{"text":"apt-get upgrade"}}]}`,
	})
}
