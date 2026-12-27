package uicomponents

// mui.fileDrop and mui.fileView (forge 55h-1), in their own file so parallel
// work on other primitives does not touch the same lines.
func init() {
	specs = append(specs, spec{id: "mui.fileDrop", title: "File drop", category: "Input",
		tags: []string{"file", "upload", "photo", "camera", "scan", "receipt", "drop", "attach"},
		description: "Takes files for a page to do something with, such as receipts to be read (forge 55h-1): dropped on it, chosen, or on a phone photographed. " +
			"Each file is uploaded for the entity type's file fields and then sent on its own with upload, whose file a record command or a graph's file input takes; what became of it is the page's to show. " +
			"The browser shows what is still being uploaded and what failed, with Try again. A photo is drawn again at most 2560 px large without where it was taken, unless original is set. For one file field of a saved record use record.fieldEditor.",
		props: `"entity":{"type":"string","description":"The entity type whose file field will hold them"},"label":{"type":"string","description":"What to drop here, such as Drop receipts here"},"hint":{"type":"string","description":"A line under it, such as which kinds of file"},` +
			`"accept":{"type":"array","items":{"type":"string"},"description":"Media types it takes, such as image/jpeg or application/pdf, and endings of names, such as .csv; any when left out"},"multiple":{"type":"boolean","description":"Several at once; one when false. true when left out"},` +
			`"camera":{"type":"boolean","description":"On a phone, a Take a photo button before the one that chooses files"},` +
			`"original":{"type":"boolean","description":"Keeps every file as it is, photos too: for files that are passed on, such as what a shop sells (forge 74c-1)"},` + disabled + `,` + sx,
		required: `"entity"`,
		events:   ev("upload", "A file was uploaded: payload {file: {id, name, size, contentType}}, once for each"),
		example:  `{"type":"mui.fileDrop","key":"drop","props":{"entity":"billingReceipt","label":"Drop receipts here","camera":true,"accept":["image/jpeg","image/png","application/pdf"]},"on":{"upload":{"handler":"onFile","payload":{"file":"event.file"}}}}`,
	}, spec{id: "mui.fileView", title: "File view", category: "Display",
		tags: []string{"file", "preview", "photo", "pdf", "receipt", "document", "viewer"},
		description: "Shows a record's file in the page, to read beside a form (forge 55h-1): a picture, which a press opens larger, a PDF in the browser's own reader, or a text; any other file is a link. " +
			"On a phone a PDF is a button that opens it. It serves the file to whoever can read the record and to no one else.",
		props: `"entity":{"type":"string","description":"The record's entity type"},"record":{"type":"string","description":"The record's id"},"field":{"type":"string","description":"The file field's id"},` +
			`"file":{"type":"object","description":"The file as the field holds it: {id, name, size, contentType}; nothing is shown without one"},"height":{"type":"number","description":"Pixels it takes at most, 480 when left out"},"small":{"type":"boolean","description":"Among other things, such as a list's card: a PDF or a text is only its button"},` + sx,
		required: `"entity","record","field"`,
		example:  `{"type":"mui.fileView","key":"receipt","props":{"entity":"billingReceipt","record":"rc-1","field":"file","height":480}}`,
	})
}
