package scans

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

const source = "features/kb/scans"

//go:embed kb-readScan.json
var readGraph []byte

// Contribute registers the page's graph and the two nodes only it needs.
func Contribute(reg *extensions.Registry, volumes func() volumeservice.Service) error {
	var g cognition.Graph
	if err := json.Unmarshal(readGraph, &g); err != nil {
		return err
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: g.ID, Order: 780, Source: source}, Graph: g, Editable: true})
	which := []cognition.Pin{
		cognition.DataPin("volume", "Library", "string", "The Library the file is in, by its id"),
		cognition.DataPin("ask", "Ask", "string", "The person's yes this page is part of, by its id"),
		cognition.DataPin("page", "Page", "number", "The page, counted from 1")}
	then := cognition.ExecPin(cognition.Then, "")
	opt := func(id, name, typ, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "kb.takeScan", Order: 1120, Source: source}, Title: "Read scan page", Category: "Files and Notes",
		Description: "Draws one scanned page of a PDF in a Library for a model to read, as the person who asked for the file to be read: whole, or in up to three overlapping parts when it is large. Continues by Nothing to do when the page was read already, the person stopped it, the file is gone or changed, or the Library was closed to AI.",
		Example:     "Read scan page after On call, its Pictures joined to Ask model",
		Tags:        []string{"pdf", "scan", "volume", "ocr"},
		Kinds:       []string{livenodes.KindAction}, External: true,
		Sample: cognition.Values{"pictures": chatservice.Pictures{}, "parts": 1.0, "pages": 3.0},
		Pins: cognition.Pins{In: append([]cognition.Pin{then}, which...),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"), cognition.ExecPin("done", "Nothing to do"),
				cognition.DataPin("pictures", "Pictures", toolsnodes.TypePictures, "The page, from top to bottom or left to right"),
				cognition.DataPin("parts", "Parts", "number", "How many pictures the page is in"),
				cognition.DataPin("pages", "Pages", "number", "How many pages the file has")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			volume, ask, page, err := of(in)
			if err != nil {
				return nil, "", err
			}
			r := volumes().TakeScan(volumeservice.TakeScanArgs{ServiceArgs: x.ServiceArgs, VolumeID: volume, Ask: ask, Page: page})
			out := cognition.Values{"pictures": chatservice.Pictures{}, "parts": 0.0, "pages": float64(r.Pages)}
			if r.Common.Code >= 300 {
				if r.Common.Code < 500 {
					// It will not be drawn another time either
					k := volumes().KeepScan(volumeservice.KeepScanArgs{ServiceArgs: x.ServiceArgs, VolumeID: volume, Ask: ask, Page: page, Error: "the page could not be drawn"})
					if k.Common.Code < 300 {
						return out, "done", nil
					}
				}
				return nil, "", failure(r.Common)
			}
			if !r.Wanted {
				return out, "done", nil
			}
			dataclass.Note(x.Context(), r.Class)
			pictures := make(chatservice.Pictures, len(r.Pictures))
			for i, p := range r.Pictures {
				pictures[i] = chatservice.Image{MIME: "image/jpeg", Data: p}
			}
			out["pictures"], out["parts"] = pictures, float64(len(pictures))
			return out, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "kb.keepScan", Order: 1121, Source: source}, Title: "Keep scan page", Category: "Files and Notes",
		Description: "Keeps what a model read on a scanned page as the page's text, so that the file can be searched, asked about and cited there. An answer that cannot be a page's text (empty, a refusal, or going round in circles) leaves the page unread, with why; [blank] is a page with nothing on it. Given an Error in place of the text, the job tries again and gives the page up after its last try; three pages given up in a row stop the file.",
		Example:     "Keep scan page after Ask model, joined by Then and by Failed",
		Tags:        []string{"pdf", "scan", "volume", "ocr"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"kept": true, "missed": ""},
		Pins: cognition.Pins{In: append(append([]cognition.Pin{then}, which...),
			opt("text", "Text", "string", "The page as the model gave it, in Markdown"),
			opt("error", "Error", "string", "Why the model gave nothing"),
			opt("usage", "Usage", "json", "Ask model's usage, for which model it was")),
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
				cognition.DataPin("kept", "Kept", "bool", "Whether the page has its text now"),
				cognition.DataPin("missed", "Missed", "string", "Why it has not")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			volume, ask, page, err := of(in)
			if err != nil {
				return nil, "", err
			}
			a := volumeservice.KeepScanArgs{ServiceArgs: x.ServiceArgs, VolumeID: volume, Ask: ask, Page: page}
			a.Text, _ = cognition.Get[string](in, "text")
			a.Error, _ = cognition.Get[string](in, "error")
			if u, _ := cognition.Get[map[string]any](in, "usage"); u != nil {
				a.Model, _ = u["model"].(string)
			}
			if job, ok := jobs.InfoOf(x.Context()); ok && a.Error != "" && job.Attempt < attempts {
				return nil, "", &jobs.Failure{Message: a.Error, Retryable: true}
			}
			r := volumes().KeepScan(a)
			if r.Common.Code >= 300 {
				return nil, "", failure(r.Common)
			}
			return cognition.Values{"kept": r.Kept, "missed": r.Missed}, cognition.Then, nil
		},
	})
	return nil
}

func of(in cognition.Values) (volume uint64, ask string, page int, err error) {
	v, _ := cognition.Get[string](in, "volume")
	ask, _ = cognition.Get[string](in, "ask")
	n, _ := cognition.Get[float64](in, "page")
	if volume, err = strconv.ParseUint(v, 10, 64); err != nil || ask == "" || n < 1 {
		return 0, "", 0, errors.New("a scanned page is named by its Library, its ask and its number")
	}
	return volume, ask, int(n), nil
}

// failure is a service's refusal as the job's: tried again when it may pass.
func failure(c features.ServiceResponse) error {
	return &jobs.Failure{Message: c.Message, Retryable: c.Code >= 500 || c.Code == http.StatusTooManyRequests, After: 5 * time.Second}
}
