package volumedto

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbdto"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// A PDF by its pages (forge 84c-1): volumeservice/Pages.go says what each
// thing is.

type OpenPagesResponse struct {
	rest.Status
	Version string         `json:"version"`
	Title   string         `json:"title,omitempty"`
	Sizes   [][2]int       `json:"sizes"`
	Outline []PagesOutline `json:"outline"`
	Unread  []int          `json:"unread"`
}

type PagesOutline struct {
	Title string `json:"title"`
	Level int    `json:"level"`
	Page  int    `json:"page"`
}

func OpenPagesResponseFrom(r volumeservice.OpenPagesResponse) OpenPagesResponse {
	out := OpenPagesResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Title: r.Title, Sizes: r.Sizes, Outline: []PagesOutline{}, Unread: r.Unread}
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

type MarkPassageRequest struct {
	Path      kbdto.VolumePath `json:"path"` // the file, without its extension
	StartLine int              `json:"startLine"`
	EndLine   int              `json:"endLine"`
	Starts    string           `json:"starts"`
	Claim     string           `json:"claim"`
}

// ToArgs converts the request to the service's MarkPassageArgs.
func (r MarkPassageRequest) ToArgs(args features.ServiceArgs) volumeservice.MarkPassageArgs {
	return volumeservice.MarkPassageArgs{ServiceArgs: args, Path: r.Path.ToVolumePath(), StartLine: r.StartLine, EndLine: r.EndLine, Starts: r.Starts, Claim: r.Claim}
}

type MarkPassageResponse struct {
	rest.Status
	Version  string `json:"version"`
	Page     int    `json:"page"`
	Passage  []Mark `json:"passage"`
	Sentence []Mark `json:"sentence"`
}

func MarkPassageResponseFrom(r volumeservice.MarkPassageResponse) MarkPassageResponse {
	return MarkPassageResponse{Status: rest.StatusFrom(r.Common), Version: r.Version, Page: r.Page, Passage: marksFrom(r.Passage), Sentence: marksFrom(r.Sentence)}
}
