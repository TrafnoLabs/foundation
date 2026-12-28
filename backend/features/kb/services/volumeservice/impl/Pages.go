package impl

import (
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// maxQuery is the longest text looked for in a file.
const maxQuery = 500

// open opens a PDF by its pages for whoever may read its Volume.
func (s *service) open(args features.ServiceArgs, path kbservice.VolumePath) (string, *pages.Opened, *features.ServiceResponse) {
	file, v, failed := s.viewed(args, path, "pdf")
	if failed != nil {
		return "", nil, failed
	}
	o, failed := v.Open(args, file)
	return file, o, failed
}

// viewed is a file to show, and what shows it, for whoever may read its
// Volume.
func (s *service) viewed(args features.ServiceArgs, path kbservice.VolumePath, typ string) (string, *pages.Viewer, *features.ServiceResponse) {
	file, failed := s.added(args, path, typ, "read")
	if failed != nil {
		return "", nil, failed
	}
	v := s.pages()
	if v == nil {
		return "", nil, args.Fail(http.StatusServiceUnavailable, log.Code("pages_unavailable").Errorf("files cannot be shown on this server"))
	}
	return file, v, nil
}

func (s *service) document(args features.ServiceArgs, path kbservice.VolumePath) (*pages.Document, *features.ServiceResponse) {
	file, v, failed := s.viewed(args, path, "word")
	if failed != nil {
		return nil, failed
	}
	return v.OpenDocument(args, file)
}

func (s *service) openPage(args features.ServiceArgs, path kbservice.VolumePath, page int) (string, *pages.Opened, *features.ServiceResponse) {
	file, o, failed := s.open(args, path)
	if failed == nil && !o.Has(page) {
		return "", nil, args.Fail(http.StatusNotFound, log.Code("no_page").Errorf("the file has no page %d", page))
	}
	return file, o, failed
}

func (s *service) OpenPages(args volumeservice.OpenPagesArgs) volumeservice.OpenPagesResponse {
	_, o, failed := s.open(args.ServiceArgs, args.Path)
	if failed != nil {
		return volumeservice.OpenPagesResponse{Common: *failed}
	}
	resp := volumeservice.OpenPagesResponse{Common: features.OK(), Version: o.Version, Title: o.Title, Sizes: make([][2]int, len(o.Pages)), Unread: o.Unread, Scans: slices.Sorted(maps.Keys(o.Scans))}
	for i, p := range o.Pages {
		resp.Sizes[i] = [2]int{int(p.Width + 0.5), int(p.Height + 0.5)}
		if resp.Sizes[i][0] < 1 || resp.Sizes[i][1] < 1 {
			resp.Sizes[i] = [2]int{612, 792} // one that could not be read
		}
	}
	for _, e := range o.Outline {
		resp.Outline = append(resp.Outline, volumeservice.PagesOutline{Title: e.Title, Level: e.Level, Page: e.Page + 1})
	}
	return resp
}

func (s *service) ReadPage(args volumeservice.ReadPageArgs) volumeservice.ReadPageResponse {
	_, o, failed := s.openPage(args.ServiceArgs, args.Path, args.Page)
	if failed != nil {
		return volumeservice.ReadPageResponse{Common: *failed}
	}
	resp := volumeservice.ReadPageResponse{Common: features.OK(), Version: o.Version}
	for _, l := range o.Pages[args.Page-1].Lines {
		line := volumeservice.PageLine{Text: l.Text, Words: make([][5]int, len(l.Words))}
		for i, w := range l.Words {
			line.Words[i] = w
		}
		resp.Lines = append(resp.Lines, line)
	}
	return resp
}

func (s *service) DrawPage(args volumeservice.DrawPageArgs) volumeservice.DrawPageResponse {
	file, o, failed := s.openPage(args.ServiceArgs, args.Path, args.Page)
	if failed != nil {
		return volumeservice.DrawPageResponse{Common: *failed}
	}
	picture, contentType, failed := s.pages().Draw(args.ServiceArgs, file, o, args.Page, args.Width)
	if failed != nil {
		return volumeservice.DrawPageResponse{Common: *failed}
	}
	return volumeservice.DrawPageResponse{Common: features.OK(), Version: o.Version, ContentType: contentType, Picture: picture}
}

func (s *service) FindInPages(args volumeservice.FindInPagesArgs) volumeservice.FindInPagesResponse {
	if q := strings.TrimSpace(args.Query); q == "" || len(q) > maxQuery {
		return volumeservice.FindInPagesResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("bad_query").Errorf("give between 1 and %d characters to find", maxQuery))}
	}
	_, o, failed := s.open(args.ServiceArgs, args.Path)
	if failed != nil {
		return volumeservice.FindInPagesResponse{Common: *failed}
	}
	found, more := o.Find(args.Query)
	return volumeservice.FindInPagesResponse{Common: features.OK(), Version: o.Version, Found: found, More: more}
}

func (s *service) ReadDocument(args volumeservice.ReadDocumentArgs) volumeservice.ReadDocumentResponse {
	d, failed := s.document(args.ServiceArgs, args.Path)
	if failed != nil {
		return volumeservice.ReadDocumentResponse{Common: *failed}
	}
	return volumeservice.ReadDocumentResponse{Common: features.OK(), Version: d.Version, Title: d.Title, Doc: d.Doc, Tracked: d.Tracked}
}

func (s *service) MarkPassage(args volumeservice.MarkPassageArgs) volumeservice.MarkPassageResponse {
	if args.Type == "word" {
		d, failed := s.document(args.ServiceArgs, args.Path)
		if failed != nil {
			return volumeservice.MarkPassageResponse{Common: *failed}
		}
		blocks, says := d.Passage(args.StartLine, args.EndLine, args.Starts, args.Claim)
		return volumeservice.MarkPassageResponse{Common: features.OK(), Version: d.Version, Blocks: blocks, Says: says}
	}
	_, o, failed := s.open(args.ServiceArgs, args.Path)
	if failed != nil {
		return volumeservice.MarkPassageResponse{Common: *failed}
	}
	page, passage, sentence := o.Passage(args.StartLine, args.EndLine, args.Starts, args.Claim)
	return volumeservice.MarkPassageResponse{Common: features.OK(), Version: o.Version, Page: page, Passage: passage, Sentence: sentence}
}

func (s *service) original(args features.ServiceArgs, file string) ([]byte, *features.ServiceResponse) {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("the file is no longer there"))
	}
	return content, nil
}
