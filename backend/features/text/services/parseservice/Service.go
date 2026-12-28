// Package parseservice parses files people upload into data (forge 40c):
// CSV first (ParseCSV, for Parse CSV and the CSV import wizard), later XLSX,
// DOCX and transcripts. Callers reach it only through the locator
// (parseproxy.Use), so it runs in process by default and serve --services
// can move it to its own process or machine; an operation may also run its
// parser in a limited child process of its own.
package parseservice

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
)

type Service interface {
	// ParseCSV reads a CSV (or semicolon, tab or bar delimited) file the
	// principal uploaded, or text given inline, into columns with detected
	// types and typed rows. Go only.
	//svc:idempotent
	ParseCSV(args ParseCSVArgs) ParseCSVResponse
	// ParseDocx reads a Word document the principal uploaded, or given
	// inline, into a document file with its comments, in a limited child
	// process (forge 35d-1). Go only.
	//svc:idempotent
	ParseDocx(args ParseDocxArgs) ParseDocxResponse
	// ParsePDF reads a PDF the principal uploaded, or given inline: its
	// pages' text, with where each word is, its headings and what kind each
	// page is, in a limited child process (forge 84b-1). Go only.
	//svc:idempotent
	ParsePDF(args ParsePDFArgs) ParsePDFResponse
	// DrawPDF draws one page of such a PDF, there too. Go only.
	//svc:idempotent
	DrawPDF(args DrawPDFArgs) DrawPDFResponse
	// ParseText reads a plain text or Markdown file the principal uploaded
	// into a document file (forge 81a-3). Go only.
	//svc:idempotent
	ParseText(args ParseTextArgs) ParseTextResponse
	// ParseArchive takes the files out of a zip the principal uploaded, in
	// a limited child process, and keeps each as a file the principal
	// uploaded (forge 81a-3). Go only.
	ParseArchive(args ParseArchiveArgs) ParseArchiveResponse
}

type ParsePDFArgs struct {
	features.ServiceArgs
	// File is an uploaded file's id; the principal must have uploaded it
	// (a service principal may read any)
	File string
	// Content is the file when no upload is named
	Content []byte
	// Pages are read at most, from the first; every one (2,000 at most)
	// when 0
	Pages int
}

type ParsePDFResponse struct {
	Common features.ServiceResponse
	// Packed is the pdfread.Doc: read it with Doc
	Packed []byte
	Name   string // the uploaded file's name
}

// Doc is what the file holds.
func (r ParsePDFResponse) Doc() (pdfread.Doc, error) { return pdfread.Unpack(r.Packed) }

type DrawPDFArgs struct {
	features.ServiceArgs
	File    string // as ParsePDFArgs'
	Content []byte
	Drawing pdfread.Drawing
}

type DrawPDFResponse struct {
	Common  features.ServiceResponse
	Picture []byte // a PNG, or a JPEG when that was asked for
}

type ParseTextArgs struct {
	features.ServiceArgs
	// File is an uploaded file's id; the principal must have uploaded it
	File string
	// Text is the content when no file is named
	Text string
	// Markdown reads headings, lists and emphasis; a file ending in .md or
	// .markdown is read so in any case
	Markdown bool
}

type ParseTextResponse struct {
	Common features.ServiceResponse
	File   json.RawMessage // the document file, {format: 1, doc}
	Name   string          // the uploaded file's name
}

type ParseArchiveArgs struct {
	features.ServiceArgs
	// File is an uploaded zip's id; the principal must have uploaded it
	File string
	// Extensions are the kinds of file taken (".docx"); every kind when empty
	Extensions []string
}

// ArchiveFile is a file of a zip: its path in it, and the file it was kept
// as, or why it was left (kind, large, broken, locked, tooMany).
type ArchiveFile struct {
	Path string           `json:"path"`
	File *records.FileRef `json:"file,omitempty"`
	Why  string           `json:"why,omitempty"`
	// Modified is when the zip says the file last changed, RFC 3339
	Modified string `json:"modified,omitempty"`
}

type ParseArchiveResponse struct {
	Common features.ServiceResponse
	Files  []ArchiveFile
	Name   string // the zip's name
}

type ParseDocxArgs struct {
	features.ServiceArgs
	// File is an uploaded file's id; the principal must have uploaded it
	// (a service principal may read any)
	File string
	// Content is the file when no upload is named
	Content []byte
}

// DocxComment is a Word comment: its author, date, text and the text it
// was made on.
type DocxComment struct {
	Author string `json:"author,omitempty"`
	Date   string `json:"date,omitempty"`
	Text   string `json:"text"`
	Quote  string `json:"quote,omitempty"`
}

type ParseDocxResponse struct {
	Common   features.ServiceResponse
	File     json.RawMessage // the document file, {format: 1, doc}
	Title    string          // the document's own title, when it has one
	Comments []DocxComment
	Warnings []string // what could not be kept
	Name     string   // the uploaded file's name
}

type ParseCSVArgs struct {
	features.ServiceArgs
	// File is an uploaded file's id (a file field's {id}); the principal
	// must have uploaded it (a service principal may read any)
	File string
	// Text is the content when no file is named
	Text      string
	Delimiter string // ",", ";", "\t" or "|"; detected when empty
	Header    *bool  // whether the first row names the columns; detected when nil
	Sample    int    // rows returned; every row when 0
	AsText    bool   // every value as written, no column's type worked out
	MaxRows   int    // data rows allowed (the records section's importMaxRows); 50 000 when 0
}

// Column is one column: its name, its detected type (text, number,
// decimal, date, dateTime, bool, email or url) and up to three examples.
type Column struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Examples []string `json:"examples"`
}

type ParseCSVResponse struct {
	Common    features.ServiceResponse
	Columns   []Column
	Rows      []map[string]any // by column name, typed by the column
	Total     int              // data rows in the file
	Delimiter string
	Header    bool
	Encoding  string // utf-8, utf-16le, utf-16be or windows-1252
	Name      string // the file's name, when a file was read
}
