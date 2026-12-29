package uicomponents

// doc.code (forge 23e-4b) is kept in its own file, appended to specs, so
// parallel work on other primitives does not touch the same lines.
func init() {
	specs = append(specs, spec{id: "doc.code", title: "Code editor", category: "Input",
		tags: []string{"code", "monaco", "script", "bash", "shell", "editor", "collaborative", "diff", "markers"},
		description: "A record's text or markdown field as code in Monaco, edited together: given entity, id and field it joins the field's collaboration room as doc.markdown does, everyone's cursors in their colour, the room's writer saving the field (record.update, as the writer) a second after typing pauses, with undo by Ctrl+Z. " +
			"language is Monaco's (shell when left out: bash scripts; also json, yaml, markdown, go, typescript …). markers are findings drawn under the text and in the margin, such as a linter's: [{line, column, endLine, endColumn, severity, message, code}], lines and columns from 1, severity error, warning, info or hint. " +
			"Given diffWith, it shows a read-only side-by-side diff of diffWith (left, such as the release's built-in text) against the field's text (right) in place of the editor. " +
			"replace {text, n} replaces the whole text in the room, once each time n changes, such as a Reset to built-in: bind it to the view state a handler sets, so only the window that asked replaces it (a replace sent to every window would apply once per window).",
		props: `"entity":{"type":"string","description":"The record's entity type"},"id":{"type":"string","description":"The record's id"},"field":{"type":"string","description":"A text or markdown field of it"},` +
			`"language":{"type":"string","description":"Monaco's language id, shell when left out"},` +
			`"markers":{"type":"array","description":"Findings drawn on the text","items":{"type":"object","properties":{"line":{"type":"integer"},"column":{"type":"integer"},"endLine":{"type":"integer"},"endColumn":{"type":"integer"},"severity":{"type":"string","enum":["error","warning","info","hint"]},"message":{"type":"string"},"code":{"type":"string","description":"The rule's name, such as SC2086"}}}},` +
			`"diffWith":{"type":"string","description":"Text to compare with: shows a read-only diff, this on the left, in place of the editor"},` +
			`"replace":{"type":"object","description":"{text, n}: the text the room's text becomes, once per new n","properties":{"text":{"type":"string"},"n":{"type":"number"}}},` +
			`"height":{"type":"number","description":"Pixels, 480 when left out"},"readOnly":{"type":"boolean","description":"Shown, not edited"},` +
			`"label":{"type":"string","description":"Its accessible name"},` + sx,
		required: `"entity","id","field"`,
		example:  `{"type":"doc.code","key":"script","props":{"entity":"infraScript","id":"builtin_maintain","field":"content","language":"shell","markers":[{"line":3,"column":5,"endLine":3,"endColumn":9,"severity":"warning","message":"Double quote to prevent globbing","code":"SC2086"}]}}`,
	})
}
