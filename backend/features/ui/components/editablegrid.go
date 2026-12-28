package uicomponents

// mui.editableGrid (forge 55g-2) is kept in its own file, appended to specs,
// so parallel work on other primitives does not touch the same lines.
func init() {
	specs = append(specs, spec{id: "mui.editableGrid", title: "Editable grid", category: "Input",
		tags: []string{"grid", "spreadsheet", "lines", "invoice", "rows", "edit", "paste", "table", "input"},
		description: "Rows typed straight into cells, as in a spreadsheet (forge 55g-2): Tab moves to the next cell, Enter to the row below (adding one after the last), the up and down arrows between rows, and cells copied from a spreadsheet are pasted across rows and columns from the cell they are pasted in. " +
			"Every row has an id; a new one gets its own. The browser holds what is typed and sends change with all the rows a moment after typing stops or the cell is left, so keep them in the page's state and bind rows to that state. " +
			"A readOnly column is worked out by the page: give it in the rows bound, such as an amount from the quantity and the rate, and it follows as soon as the server answers. " +
			"Choosing an option of a select column whose option has fill sets those other cells of the row too (an item's price). On a phone each row is a card of labelled fields. For records themselves use record.form or an editor column of mui.table.",
		props: `"columns":{"type":"array","items":{"type":"object","properties":{` +
			`"field":{"type":"string","description":"The cell's name in the row"},"title":{"type":"string"},` +
			`"type":{"type":"string","enum":["text","decimal","date","select","bool"],"description":"text when left out; decimal keeps the exact text typed, such as 12.50, and takes $1,240.50 when pasted; date is YYYY-MM-DD"},` +
			`"width":{"type":"number","description":"Pixels; a column without one shares what is left"},"placeholder":{"type":"string"},` +
			`"readOnly":{"type":"boolean","description":"Shown, never typed: the page works it out"},` +
			`"options":{"type":"array","description":"A select column's choices","items":{"type":"object","properties":{"value":{"type":"string"},"label":{"type":"string"},"fill":{"type":"object","description":"Other cells of the row this choice sets: field → value"}},"required":["value"]}}},"required":["field"]}},` +
			`"rows":{"type":"array","description":"The rows, each with an id and its cells by field","items":{"type":"object"}},` +
			`"newRow":{"type":"object","description":"The cells a new row starts with, such as {\"quantity\": \"1\"}"},` +
			`"addLabel":{"type":"string","description":"The button under the rows; Add a row when left out"},` +
			`"maxRows":{"type":"integer","description":"How many rows it takes, 200 when left out; pasted rows past it are left out and said"},` +
			`"problems":{"type":"object","description":"Row id → what is wrong with it, shown under the row"},` +
			`"fixed":{"type":"boolean","description":"The rows are the page's: their cells are typed in, but none is added, removed or moved (forge 83a-2)"},"readOnly":{"type":"boolean","description":"Shows the rows without anything to type in"},"label":{"type":"string","description":"What the grid is called to a screen reader, such as Invoice lines"},` + sx,
		required: `"columns","rows"`,
		events:   ev("change", "The rows changed: payload {rows}, all of them in order, readOnly cells left out"),
		example:  `{"type":"mui.editableGrid","key":"lines","props":{"label":"Lines","newRow":{"quantity":"1"},"columns":[{"field":"description","title":"Description"},{"field":"quantity","title":"Quantity","type":"decimal","width":100},{"field":"amount","title":"Amount","type":"decimal","readOnly":true,"width":120}]},"bind":{"rows":"state.lines"},"on":{"change":{"handler":"onLines","payload":{"rows":"event.rows"}}}}`,
	})
}
