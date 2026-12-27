package uicomponents

// map.canvas (forge 81b-5), in its own file so parallel work on other
// primitives does not touch the same lines.
func init() {
	const point = `{"type":"array","description":"[x, y] in map widths, from the upper left","items":{"type":"number"}}`
	specs = append(specs, spec{id: "map.canvas", title: "Map canvas", category: "Display",
		tags: []string{"map", "world", "places", "geography", "draw", "brush", "travel", "book", "game"},
		description: "A map drawn on the server, with its places to take hold of (forge 81b-5): the picture is svg, and places, a path and what is chosen are drawn over it. Points are [x, y] with x from 0 to 1 and y from 0 to tall. " +
			"With editable, a row of tools draws on it: places are dragged, and brushes, rivers, roads, borders and names of regions are drawn, each gesture sent as one edit for a command to keep, such as manuscript.map.edit; the browser shows it at once and until the picture that has it comes. " +
			"A part may be marked to be kept when the map is drawn again (keep), and a line drawn over a distance somebody knows sets its scale. put names a place that the next click puts on the map. It zooms, and with download it is saved as SVG or PNG. It keeps nothing: bind it to a query's map.",
		props: `"svg":{"type":"string","description":"The map's picture, a whole SVG document"},"picture":{"type":"string","description":"The address of a picture the svg has in it, from this server; it is put in for the browser to draw"},"tall":{"type":"number","description":"Its height for a width of 1; 0.75 when left out"},` +
			`"ink":{"type":"object","description":"The colours names are written in: {text, halo, road}"},"width":{"type":"number","description":"How many km it is across, for the scale and distances"},` +
			`"places":{"type":"array","description":"What is on it: {id, title, at, text (where its name goes), side (start, middle or end), mark (dot, square, ring or none), inside (there is a map of it)}","items":{"type":"object"}},` +
			`"lines":{"type":"array","description":"Rivers, roads and borders to choose: {id, line, points, label}","items":{"type":"object"}},"regions":{"type":"array","description":"Names of regions to choose: {id, name, at}","items":{"type":"object"}},` +
			`"selected":{"type":"string","description":"The id of what is chosen"},"path":{"type":"array","description":"A path to draw over it","items":` + point + `},"stops":{"type":"array","description":"Numbered stops along it: {n, at, label}","items":{"type":"object"}},` +
			`"editable":{"type":"boolean","description":"Whether there are tools to change it"},"blank":{"type":"boolean","description":"It is a picture of the author's own: no tools for land"},"put":{"type":"string","description":"The title of a place the next click puts on it; none when empty"},` +
			`"keep":{"type":"array","description":"Parts marked to be kept: {at, radius}","items":{"type":"object"}},"download":{"type":"string","description":"A file name to save it under, without its ending; no button when empty"},` +
			`"height":{"type":"number","description":"Pixels it is high at most; as wide as there is room when left out"},"label":{"type":"string","description":"Its accessible name, Map when left out"},` + sx,
		required: `"svg"`,
		events: ev("select", "A place, line or region was chosen, or nothing: payload {id, kind: place, line, region or empty}", "open", "A place was pressed twice: payload {id}", "edit", "Something was changed: payload {edits: [{kind, …}]}, one gesture",
			"put", "The place to put on it was given its place: payload {at}", "keep", "The parts to keep changed: payload {keep: [{at, radius}]}", "undo", "Ctrl+Z was pressed on it", "redo", "Ctrl+Shift+Z or Ctrl+Y was pressed on it"),
		example: `{"type":"map.canvas","key":"map","props":{"svg":"<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 1600 1200\"/>","width":400,"places":[{"id":"a","title":"Tolland","at":[0.4,0.3],"text":[0.41,0.3],"side":"start","mark":"dot"}]},"on":{"select":{"handler":"onSelect","payload":{"id":"event.id"}}}}`,
	})
}
