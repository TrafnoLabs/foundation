package impl

import (
	"os"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

var log = logging.In("parse")

type service struct {
	files    func() filesservice.Service
	maxBytes int
	docxRead docx.Reader
	zipRead  archive.Reader
	pdfRead  pdfread.Reader
	xlsxRead xlsx.Converter
}

// docx is the Word reader: the one given, else a child process of this
// program (which calls docx.ChildRequested first thing in main).
func (s *service) docx() docx.Reader {
	if s.docxRead != nil {
		return s.docxRead
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return docx.ChildReader(exe)
}

// zip is the zip reader: the one given, else a child process of this
// program (which calls archive.ChildRequested first thing in main).
func (s *service) zip() archive.Reader {
	if s.zipRead != nil {
		return s.zipRead
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return archive.ChildReader(exe)
}

// pdf is the PDF reader: the one given, else a child process of this
// program (which calls pdfread.ChildRequested first thing in main).
func (s *service) pdf() pdfread.Reader {
	if s.pdfRead != nil {
		return s.pdfRead
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return pdfread.Child(exe)
}

// xlsx is the Excel reader: the one given, else a child process of this
// program (which calls xlsx.ChildRequested first thing in main).
func (s *service) xlsx() xlsx.Converter {
	if s.xlsxRead != nil {
		return s.xlsxRead
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return xlsx.Child(exe)
}

type Option func(*service)

// WithFiles is where uploaded files are read (the files service, through
// the locator); without it only inline text is parsed.
func WithFiles(files func() filesservice.Service) Option {
	return func(s *service) { s.files = files }
}

// WithDocx reads Word documents with read (docx.Read in tests) rather
// than in a child process.
func WithDocx(read docx.Reader) Option { return func(s *service) { s.docxRead = read } }

// WithZip reads zips with read (archive.InProcess in tests) rather than in
// a child process.
func WithZip(read archive.Reader) Option { return func(s *service) { s.zipRead = read } }

// WithPDF reads PDFs with read (pdfread.InProcess in tests) rather than in
// a child process.
func WithPDF(read pdfread.Reader) Option { return func(s *service) { s.pdfRead = read } }

// WithXlsx reads Excel files with read (xlsx.InProcess in tests) rather than
// in a child process.
func WithXlsx(read xlsx.Converter) Option { return func(s *service) { s.xlsxRead = read } }

// WithMaxBytes bounds the files read; 64 MB when left out.
func WithMaxBytes(n int) Option { return func(s *service) { s.maxBytes = n } }

var (
	instance parseservice.Service
	once     sync.Once
)

// CreateService returns the parse service, built on first call.
func CreateService(opts ...Option) parseservice.Service {
	once.Do(func() { instance = New(opts...) })
	return instance
}

// New builds a service that is not the singleton, for tests.
func New(opts ...Option) parseservice.Service {
	s := &service{maxBytes: 64 << 20}
	for _, o := range opts {
		o(s)
	}
	return s
}
