package volumedto

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// A PDF by its pages (forge 84c-1), a Word file as a document (84c-3): volumeservice/Pages.go says what each
// thing is.

type OpenPagesResponse struct {
	rest.Status
	Version string         `json:"version"`
	Title   string         `json:"title,omitempty"`
	Sizes   [][2]int       `json:"sizes"`
	Outline []PagesOutline `json:"outline"`
	Unread  []int          `json:"unread"`
	Scans   []int          `json:"scans"`
}

type PagesOutline struct {
	Title string `json:"title"`
	Level int    `json:"level"`
	Page  int    `json:"page"`
}

func OpenPagesResponseFrom(r volumeservice.OpenPagesResponse) OpenPagesResponse {
	out := OpenPagesResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Title: r.Title, Sizes: r.Sizes, Outline: []PagesOutline{}, Unread: r.Unread, Scans: r.Scans}
	for _, o := range r.Outline {
		out.Outline = append(out.Outline, PagesOutline(o))
	}
	return out
}

type PageLine struct {
	Text  string   `json:"text"`
	Words [][5]int `json:"words"`
}

type ReadPageResponse struct {
	rest.Status
	Version string     `json:"version"`
	Lines   []PageLine `json:"lines"`
}

func ReadPageResponseFrom(r volumeservice.ReadPageResponse) ReadPageResponse {
	out := ReadPageResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Lines: []PageLine{}}
	for _, l := range r.Lines {
		out.Lines = append(out.Lines, PageLine(l))
	}
	return out
}

type Mark struct {
	Page int    `json:"page"`
	Box  [4]int `json:"box"`
}

func marksFrom(marks []volumeservice.Mark) []Mark {
	out := make([]Mark, len(marks))
	for i, m := range marks {
		out[i] = Mark(m)
	}
	return out
}

type FindInPagesResponse struct {
	rest.Status
	Version string   `json:"version"`
	Found   [][]Mark `json:"found"`
	More    bool     `json:"more"`
}

func FindInPagesResponseFrom(r volumeservice.FindInPagesResponse) FindInPagesResponse {
	out := FindInPagesResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Found: [][]Mark{}, More: r.More}
	for _, f := range r.Found {
		out.Found = append(out.Found, marksFrom(f))
	}
	return out
}

type ReadDocumentResponse struct {
	rest.Status
	Version string          `json:"version"`
	Title   string          `json:"title,omitempty"`
	Doc     json.RawMessage `json:"doc,omitempty"`
	Tracked bool            `json:"tracked,omitempty"`
}

func ReadDocumentResponseFrom(r volumeservice.ReadDocumentResponse) ReadDocumentResponse {
	return ReadDocumentResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Title: r.Title, Doc: r.Doc, Tracked: r.Tracked}
}

type MarkPassageRequest struct {
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Starts    string `json:"starts"`
	Claim     string `json:"claim"`
}

// ToArgs converts the request to the service's MarkPassageArgs for a file.
func (r MarkPassageRequest) ToArgs(args features.ServiceArgs, file kbservice.VolumePath, typ string) volumeservice.MarkPassageArgs {
	return volumeservice.MarkPassageArgs{ServiceArgs: args, Path: file, Type: typ, StartLine: r.StartLine, EndLine: r.EndLine, Starts: r.Starts, Claim: r.Claim}
}

type MarkPassageResponse struct {
	rest.Status
	Version  string `json:"version"`
	Page     int    `json:"page"`
	Passage  []Mark `json:"passage"`
	Sentence []Mark `json:"sentence"`
	Blocks   []int  `json:"blocks,omitempty"`
	Says     string `json:"says,omitempty"`
}

func MarkPassageResponseFrom(r volumeservice.MarkPassageResponse) MarkPassageResponse {
	return MarkPassageResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Page: r.Page, Passage: marksFrom(r.Passage), Sentence: marksFrom(r.Sentence), Blocks: r.Blocks, Says: r.Says}
}
