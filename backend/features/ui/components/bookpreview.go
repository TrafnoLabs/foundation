package uicomponents

// book.preview (forge 81d-2), in its own file so parallel work on other
// primitives does not touch the same lines.
func init() {
	specs = append(specs, spec{id: "book.preview", title: "Book preview", category: "Display",
		tags: []string{"book", "epub", "preview", "reader", "publish", "phone", "tablet"},
		description: "A book's edition as its readers will have it (forge 81d-2): the EPUB made of it as it is now, in Axiom's own EPUB reader, in a frame as wide as a phone, a tablet or the page. " +
			"Give it the preview address and the stamp of the story.edition query; when the stamp changes it is drawn again and stays at the passage it was at. On a phone it is a button that opens the book.",
		props: `"url":{"type":"string","description":"The preview's address, from the story.edition query"},"version":{"type":"string","description":"What the book is made from, the query's stamp: drawn again when it changes"},` +
			`"device":{"type":"string","enum":["phone","tablet","wide"],"description":"How wide it is shown; phone when left out"},"height":{"type":"number","description":"Pixels it is high, 640 when left out"},"title":{"type":"string","description":"The book's title, which names the frame"},` + sx,
		required: `"url"`,
		example:  `{"type":"book.preview","key":"preview","props":{"device":"phone"},"bind":{"url":"query:edition.preview","version":"query:edition.stamp","device":"state.device"}}`,
	})
}
