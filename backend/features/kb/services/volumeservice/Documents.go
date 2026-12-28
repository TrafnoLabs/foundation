package volumeservice

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// MaxDocumentBytes is the largest document file a save or CreateFile
// stores (forge 35a-1); a larger one is refused with document_too_large.
const MaxDocumentBytes = 5 << 20

// IsText reports whether a file type is text the index, retrieval and
// kb.read take: markdown as it is, a document and a workbook through
// their derived Markdown, a PDF and a Word file through the text kept beside
// them (TextOf).
func IsText(fileType string) bool {
	_, ok := FileTypeOf(fileType)
	return ok
}

// TextOf is the Markdown of what ReadSource gives for a file: a markdown file's own text,
// a document's derived Markdown (prosemirror.Markdown), whose lines are
// what citations of a document name, a workbook's rows as tables, and what a
// PDF or Word file was read to say.
func TextOf(fileType string, content []byte) (string, error) {
	switch fileType {
	case "markdown":
		return string(content), nil
	case "document":
		doc, err := prosemirror.Parse(content)
		if err != nil {
			return "", err
		}
		return prosemirror.Markdown(doc), nil
	case "sheet":
		if len(content) == 0 {
			return "", nil
		}
		book, err := sheet.Parse(content)
		if err != nil {
			return "", err
		}
		text, _ := book.Markdown()
		return text, nil
	case "pdf", "word":
		kept, err := keptText(content)
		return kept.Text, err
	}
	return "", fmt.Errorf("volumeservice: %q files have no text", fileType)
}

// StoredFile checks content a writer or CreateFile stores as a file of a
// type that has a shape of its own; any other is kept as it is.
func StoredFile(args features.ServiceArgs, fileType string, content []byte) ([]byte, *features.ServiceResponse) {
	switch fileType {
	case "document":
		return DocumentFile(args, content)
	case "sheet":
		return SheetFile(args, content)
	}
	return content, nil
}

// SheetFile checks content stored as a workbook (forge 80a-4), which is
// kept byte for byte. Empty content is an empty workbook.
func SheetFile(args features.ServiceArgs, content []byte) ([]byte, *features.ServiceResponse) {
	if len(content) == 0 {
		return sheet.Empty(strconv.FormatUint(features.NewTSID(), 36)), nil
	}
	if len(content) > MaxDocumentBytes {
		return nil, args.Fail(http.StatusRequestEntityTooLarge, Log.Code("document_too_large").Errorf("the spreadsheet is %d KB, more than the %d KB allowed", len(content)>>10, MaxDocumentBytes>>10))
	}
	if _, err := sheet.Parse(content); err != nil {
		return nil, args.Fail(http.StatusBadRequest, Log.Code("invalid_document").Wrap(err))
	}
	return content, nil
}

// DocumentFile checks content a writer or CreateFile stores as a document:
// a document file, kept byte for byte, or a bare ProseMirror doc, wrapped
// as one (prosemirror.Envelope). Empty content is an empty document.
func DocumentFile(args features.ServiceArgs, content []byte) ([]byte, *features.ServiceResponse) {
	if len(content) == 0 {
		return prosemirror.Empty(), nil
	}
	if len(content) > MaxDocumentBytes {
		return nil, args.Fail(http.StatusRequestEntityTooLarge, Log.Code("document_too_large").Errorf("the document is %d KB, more than the %d KB allowed", len(content)>>10, MaxDocumentBytes>>10))
	}
	file, err := prosemirror.Envelope(content)
	if err != nil {
		return nil, args.Fail(http.StatusBadRequest, Log.Code("invalid_document").Wrap(err))
	}
	return file, nil
}
