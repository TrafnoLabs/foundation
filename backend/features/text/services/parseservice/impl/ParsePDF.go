package impl

import (
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

func (s *service) ParsePDF(args parseservice.ParsePDFArgs) parseservice.ParsePDFResponse {
	content, name, fail := s.pdfFile(args.ServiceArgs, args.File, args.Content)
	if fail != nil {
		return parseservice.ParsePDFResponse{Common: *fail}
	}
	doc, err := s.pdf().Read(args.Context(), content, pdfread.Options{Pages: args.Pages})
	if err != nil {
		return parseservice.ParsePDFResponse{Common: *pdfFail(args.ServiceArgs, err)}
	}
	packed, err := doc.Pack()
	if err != nil {
		return parseservice.ParsePDFResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return parseservice.ParsePDFResponse{Common: features.OK(), Packed: packed, Name: name}
}

func (s *service) DrawPDF(args parseservice.DrawPDFArgs) parseservice.DrawPDFResponse {
	content, _, fail := s.pdfFile(args.ServiceArgs, args.File, args.Content)
	if fail != nil {
		return parseservice.DrawPDFResponse{Common: *fail}
	}
	b, err := s.pdf().Draw(args.Context(), content, args.Drawing)
	if err != nil {
		return parseservice.DrawPDFResponse{Common: *pdfFail(args.ServiceArgs, err)}
	}
	return parseservice.DrawPDFResponse{Common: features.OK(), Picture: b}
}

// pdfFile is the PDF asked about, once the caller may read it.
func (s *service) pdfFile(args features.ServiceArgs, file string, content []byte) ([]byte, string, *features.ServiceResponse) {
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, parseservice.Action, resource).Err(parseservice.Action, resource); err != nil {
		return nil, "", args.Fail(authz.Status, err)
	}
	if s.pdf() == nil {
		return nil, "", args.Fail(http.StatusServiceUnavailable, log.Code("pdf_unavailable").New("PDFs cannot be read here"))
	}
	if file == "" {
		return content, "", nil
	}
	return s.read(args, file)
}

func pdfFail(args features.ServiceArgs, err error) *features.ServiceResponse {
	for _, k := range []struct {
		err    error
		status uint16
		code   string
	}{
		{pdfread.ErrLocked, http.StatusBadRequest, "pdf_locked"},
		{pdfread.ErrNotPDF, http.StatusBadRequest, "not_a_pdf"},
		{pdfread.ErrDamaged, http.StatusBadRequest, "pdf_unreadable"},
		{pdfread.ErrTooLong, http.StatusBadRequest, "pdf_too_long"},
		{pdfread.ErrTooLarge, http.StatusRequestEntityTooLarge, "file_too_large"},
		{pdfread.ErrNoPage, http.StatusNotFound, "pdf_no_page"},
	} {
		if errors.Is(err, k.err) {
			return args.Fail(k.status, log.Code(k.code).New(err.Error()))
		}
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}
