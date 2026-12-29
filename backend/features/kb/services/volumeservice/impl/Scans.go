package impl

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// The scanned pages of PDFs, read by a model (forge 84c-2).

// scanned is a PDF whose scanned pages may be read, and those that were not
// yet.
type scanned struct {
	file, dir string // the file, and the folder of its Volume
	marker    volumeservice.Marker
	class     dataclass.Class
	hash      string
	scans     volumeservice.Scans
	left      []int
	pictures  []int // how many each page left is shown in
}

func (s *service) scanned(args features.ServiceArgs, path kbservice.VolumePath) (scanned, *features.ServiceResponse) {
	file, failed := s.added(args, path, "pdf", "write")
	if failed != nil {
		return scanned{}, failed
	}
	v := s.pages()
	if v == nil || s.scans() == nil {
		return scanned{}, args.Fail(http.StatusServiceUnavailable, log.Code("scans_unavailable").Errorf("scans cannot be read on this server"))
	}
	root := s.rootOf(file)
	out := scanned{file: file, class: volumeservice.ClassOf(root, filepath.Dir(file))}
	out.marker, _ = volumeservice.VolumeOf(root, filepath.Dir(file))
	out.dir, _ = volumeservice.DirOf(root, out.marker.ID)
	if out.class == dataclass.Closed {
		return out, args.Fail(http.StatusForbidden, log.Code("closed_to_ai").Wrap(volumeservice.ErrClosed))
	}
	o, failed := v.Open(args, file)
	if failed != nil {
		return out, failed
	}
	out.hash, out.scans = o.Version, volumeservice.ReadScans(file, o.Version)
	for _, p := range pages.ForModel(o.Doc) {
		if _, read := out.scans.Texts[p]; !read {
			out.left, out.pictures = append(out.left, p), append(out.pictures, partsOf(o.Pages[p-1]))
		}
	}
	return out, nil
}

func (s *service) quote(args features.ServiceArgs, f scanned) (volumeservice.ScanQuote, *features.ServiceResponse) {
	if len(f.left) == 0 {
		return volumeservice.ScanQuote{}, args.Fail(http.StatusConflict, log.Code("nothing_to_scan").Errorf("the file has no page left for a model to read"))
	}
	q, err := s.scans().Quote(args, f.class, f.pictures[:min(len(f.left), volumeservice.MaxScanPages)])
	if err != nil {
		return q, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return q, nil
}

func (s *service) QuoteScan(args volumeservice.QuoteScanArgs) volumeservice.QuoteScanResponse {
	f, failed := s.scanned(args.ServiceArgs, args.Path)
	if failed != nil {
		return volumeservice.QuoteScanResponse{Common: *failed}
	}
	q, failed := s.quote(args.ServiceArgs, f)
	if failed != nil {
		return volumeservice.QuoteScanResponse{Common: *failed}
	}
	n := min(len(f.left), volumeservice.MaxScanPages)
	return volumeservice.QuoteScanResponse{Common: features.OK(), Quote: q, Pages: n, Rest: len(f.left) - n}
}

func (s *service) StartScan(args volumeservice.StartScanArgs) volumeservice.StartScanResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.StartScanResponse {
		return volumeservice.StartScanResponse{Common: *f}
	}
	if sa.Principal.Kind != features.PrincipalUser {
		return fail(sa.Fail(http.StatusForbidden, log.Code("person_needed").Errorf("only a person may have a scan read, since it costs them")))
	}
	f, failed := s.scanned(sa, args.Path)
	if failed != nil {
		return fail(failed)
	}
	now := time.Now().UTC()
	if f.scans.Active(now) {
		return volumeservice.StartScanResponse{Common: features.OK()}
	}
	if args.Auto {
		rule := f.marker.Scans
		if rule == nil || rule.By != sa.Principal.UserID || f.scans.Ask.ID != "" || len(f.left) == 0 ||
			volumeservice.RulePages(f.dir, now)+len(f.left) > rule.Pages {
			// A file is read whole or waits for a person
			return volumeservice.StartScanResponse{Common: features.OK()}
		}
	}
	q, failed := s.quote(sa, f)
	if failed != nil {
		return fail(failed)
	}
	if q.Refused != "" {
		return fail(sa.Fail(http.StatusForbidden, log.Code(q.Code).New(q.Refused)))
	}
	ask := volumeservice.ScanAsk{ID: strconv.FormatUint(features.NewTSID(), 10), By: sa.Principal.UserID, Auto: args.Auto,
		Pages: f.left[:min(len(f.left), volumeservice.MaxScanPages)]}
	if args.Auto {
		if err := volumeservice.AddRulePages(f.dir, now, len(ask.Pages)); err != nil {
			return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
	}
	if err := volumeservice.AddScan(f.file, volumeservice.ScanLine{Hash: f.hash, At: now, Ask: &ask}); err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	if err := s.scans().Read(sa, f.marker.ID, ask, f.hash); err != nil {
		_ = s.stopScan(f.file, f.hash, ask.ID, "the server could not begin")
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	return volumeservice.StartScanResponse{Common: features.OK(), Started: true}
}

func (s *service) stopScan(file, hash, ask, why string) error {
	err := volumeservice.AddScan(file, volumeservice.ScanLine{Hash: hash, At: time.Now().UTC(), Of: ask, Stop: true, Why: why})
	s.publish(volumeservice.FileEvent{Op: volumeservice.FileAgain, File: file}) // what was read goes in
	return err
}

func (s *service) StopScan(args volumeservice.StopScanArgs) volumeservice.StopScanResponse {
	sa := args.ServiceArgs
	file, failed := s.added(sa, args.Path, "pdf", "write")
	if failed != nil {
		return volumeservice.StopScanResponse{Common: *failed}
	}
	if state, ok := volumeservice.ReadKept(file); ok {
		if scans := volumeservice.ReadScans(file, state.Hash); len(scans.Left()) > 0 {
			if err := s.stopScan(file, state.Hash, scans.Ask.ID, ""); err != nil {
				return volumeservice.StopScanResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
			}
		}
	}
	return volumeservice.StopScanResponse{Common: features.OK()}
}

func (s *service) SetScanRule(args volumeservice.SetScanRuleArgs) volumeservice.SetScanRuleResponse {
	sa := args.ServiceArgs
	fail := func(f *features.ServiceResponse) volumeservice.SetScanRuleResponse {
		return volumeservice.SetScanRuleResponse{Common: *f}
	}
	dir, failed := s.writable(sa, args.Path)
	if failed != nil {
		return fail(failed)
	}
	marker, err := volumeservice.ReadMarker(dir)
	if err != nil {
		return fail(sa.Fail(http.StatusBadRequest, log.Code("not_volume").Errorf("folder %q is not a Library", s.rel(dir))))
	}
	switch {
	case !args.On:
		marker.Scans = nil
	case sa.Principal.Kind != features.PrincipalUser:
		return fail(sa.Fail(http.StatusForbidden, log.Code("person_needed").Errorf("only a person may have scans read, since it costs them")))
	case args.Pages < 1 || args.Pages > 100_000:
		return fail(sa.Fail(http.StatusBadRequest, log.Code("bad_limit").Errorf("the limit is between 1 and 100,000 pages a month")))
	default:
		rule := volumeservice.ScanRule{By: sa.Principal.UserID, Pages: args.Pages, Since: time.Now().UTC()}
		if marker.Scans != nil {
			rule.Since = marker.Scans.Since
		}
		marker.Scans = &rule
	}
	if err := writeMarker(dir, marker); err != nil {
		return fail(sa.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	return volumeservice.SetScanRuleResponse{Common: features.OK()}
}

// asked is the file a page's job is about, under whatever name it has now,
// "" when it is gone or replaced.
func (s *service) asked(args features.ServiceArgs, volume uint64, ask string) (string, volumeservice.Scans, *features.ServiceResponse) {
	root := kbservice.RootFor(s.root, args.Principal)
	dir, ok := volumeservice.DirOf(root, volume)
	if !ok {
		return "", volumeservice.Scans{}, nil
	}
	if failed := volumeservice.Check(args, root, dir, "read"); failed != nil {
		return "", volumeservice.Scans{}, failed
	}
	file, ok := volumeservice.ScanOf(dir, ask)
	if !ok {
		return "", volumeservice.Scans{}, nil
	}
	hash, err := volumeservice.HashFile(file)
	if err != nil {
		return "", volumeservice.Scans{}, nil
	}
	return file, volumeservice.ReadScans(file, hash), nil
}

// The pictures of a page: what Ask model takes for a call, with some room.
const pictureBytes = 360 << 10

func (s *service) TakeScan(args volumeservice.TakeScanArgs) volumeservice.TakeScanResponse {
	sa := args.ServiceArgs
	nothing := volumeservice.TakeScanResponse{Common: features.OK()}
	file, scans, failed := s.asked(sa, args.VolumeID, args.Ask)
	if failed != nil {
		return volumeservice.TakeScanResponse{Common: *failed}
	}
	if file == "" || !scans.Wants(args.Ask, args.Page) {
		return nothing
	}
	root, dir := s.rootOf(file), filepath.Dir(file)
	class := volumeservice.ClassOf(root, dir)
	why := ""
	switch {
	case class == dataclass.Closed:
		why = "its Library was closed to AI"
	case !volumeservice.May(sa, root, dir, "write"):
		why = "the person who asked may no longer change this Library"
	}
	if why != "" {
		_ = s.stopScan(file, scans.Hash, args.Ask, why)
		return nothing
	}
	v := s.pages()
	if v == nil {
		return volumeservice.TakeScanResponse{Common: *sa.Fail(http.StatusServiceUnavailable, log.Code("pages_unavailable").Errorf("files cannot be shown on this server"))}
	}
	o, failed := v.Open(sa, file)
	if failed != nil {
		return volumeservice.TakeScanResponse{Common: *failed}
	}
	if !o.Has(args.Page) || o.Version != scans.Hash {
		return nothing
	}
	pictures, failed := s.pictures(sa, v, file, o, args.Page)
	if failed != nil {
		return volumeservice.TakeScanResponse{Common: *failed}
	}
	return volumeservice.TakeScanResponse{Common: features.OK(), Wanted: true, Name: filepath.Base(file), Pages: o.Count, Class: class, Pictures: pictures}
}

// partsOf is how many pictures a page is shown in.
func partsOf(p pdfread.Page) int {
	long, short := max(p.Width, p.Height), max(1, min(p.Width, p.Height))
	switch {
	case long > 1800, long > 4*short:
		return pdfread.MaxParts
	case long > 1000, long > 2.2*short:
		return 2
	}
	return 1
}

// pictures are a page as a model is shown it: whole, or in two or three parts
// when it is large, or much longer than it is wide, since a model looks at
// every picture at about the same size.
func (s *service) pictures(args features.ServiceArgs, v *pages.Viewer, file string, o *pages.Opened, page int) (out [][]byte, _ *features.ServiceResponse) {
	p := o.Pages[page-1]
	parts := partsOf(p)
	content, failed := s.original(args, file)
	if failed != nil {
		return nil, failed
	}
	width := pdfread.MaxWidth
	if parts == 1 && p.Width <= p.Height {
		width = 1500
	}
	for i := range parts {
		resp := v.Parse().DrawPDF(parseservice.DrawPDFArgs{ServiceArgs: args, Content: content,
			Drawing: pdfread.Drawing{Page: page - 1, Width: width, JPEG: true, Part: i, Parts: parts, Most: pictureBytes / parts}})
		if resp.Common.Code >= 300 {
			return nil, &resp.Common
		}
		out = append(out, resp.Picture)
	}
	return out, nil
}

// mergeEvery is how many pages are read before they go into the file's text,
// so that chat finds the first of a long scan while the rest is read.
const mergeEvery = 10

func (s *service) KeepScan(args volumeservice.KeepScanArgs) volumeservice.KeepScanResponse {
	sa := args.ServiceArgs
	file, scans, failed := s.asked(sa, args.VolumeID, args.Ask)
	if failed != nil {
		return volumeservice.KeepScanResponse{Common: *failed}
	}
	if file == "" || !volumeservice.May(sa, s.rootOf(file), filepath.Dir(file), "write") {
		return volumeservice.KeepScanResponse{Common: features.OK()}
	}
	line := volumeservice.ScanLine{Hash: scans.Hash, At: time.Now().UTC(), Of: args.Ask, Page: args.Page, Model: args.Model}
	if args.Error != "" {
		line.Missed, line.Failed = args.Error, true
	} else {
		line.Text, line.Missed = pageText(args.Text)
	}
	if err := volumeservice.AddScan(file, line); err != nil {
		return volumeservice.KeepScanResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	now := volumeservice.ReadScans(file, scans.Hash)
	switch {
	case now.Failing() && len(now.Left()) > 0:
		if err := s.stopScan(file, scans.Hash, args.Ask, args.Error); err != nil {
			return volumeservice.KeepScanResponse{Common: *sa.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
	case len(now.Left()) == 0, line.Missed == "" && len(now.Texts)%mergeEvery == 0:
		s.publish(volumeservice.FileEvent{Op: volumeservice.FileAgain, File: file})
	}
	return volumeservice.KeepScanResponse{Common: features.OK(), Kept: line.Missed == "", Missed: line.Missed}
}

// maxPageText is more than any page holds.
const maxPageText = 40_000

var (
	wholeFence = regexp.MustCompile("(?s)^```[a-zA-Z]*\\s*\\n(.*?)\\n?```$")
	refusing   = regexp.MustCompile(`(?i)^(i['’]?m sorry|i am sorry|sorry,|i can['’]?t|i cannot|i can not|i['’]?m unable|i am unable|i['’]?m not able|unfortunately,? i|as an ai)\b`)
	unreadable = regexp.MustCompile(`(?i)\[unreadable\]`)
)

// pageText is a model's answer as the page's text, empty for a blank page, or
// why it cannot be one.
func pageText(text string) (string, string) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if m := wholeFence.FindStringSubmatch(text); m != nil && !strings.Contains(m[1], "```") {
		text = strings.TrimSpace(m[1])
	}
	switch {
	case text == "":
		return "", "the model gave no text"
	case strings.EqualFold(strings.Trim(text, "[]. "), "blank"):
		return "", ""
	case len(text) < 600 && refusing.MatchString(text):
		return "", "the model did not read it"
	case len(text) > maxPageText || repeats(text):
		return "", "the model gave more than a page can hold"
	case strings.TrimSpace(unreadable.ReplaceAllString(text, "")) == "":
		return "", "nothing on it could be made out"
	}
	return text, ""
}

// repeats tells whether a model went round in circles, as one sometimes does
// on a page of patterns.
func repeats(text string) bool {
	last, times := "", 0
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if l != last {
			last, times = l, 0
		}
		if times++; times > 100 {
			return true
		}
	}
	return false
}
