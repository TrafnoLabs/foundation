package library

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

// Hit is one passage nexus.space.search found.
type Hit struct {
	Volume    string `json:"volume"`
	Path      string `json:"path"` // in the Volume, with '/'
	Title     string `json:"title"`
	Heading   string `json:"heading,omitempty"`
	Text      string `json:"text"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	Page      int    `json:"page,omitempty"` // of a PDF, from 1 (forge 84b-3)
	PageEnd   int    `json:"pageEnd,omitempty"`
	Scan      bool   `json:"scan,omitempty"` // read from a scan (forge 84c-2)
}

// Found is nexus.space.search's value.
type Found struct {
	Space   string `json:"space"`
	Query   string `json:"query"`
	Hits    []Hit  `json:"hits"`
	Refused string `json:"refused,omitempty"`
}

// MaxQuery bounds a search's words.
const MaxQuery = 300

// ContributeSearch registers nexus.space.search.
func ContributeSearch(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.space.search", Source: "nexus"}, Title: "Search a space's library",
		Description: "Searches the Volumes a Nexus space attaches, and only those, by meaning and keywords (forge 68s-3), for whoever holds a role in the space, guests included: {space, query, hits: [{volume, path, title, heading, text, startLine, endLine, and page and pageEnd in a PDF}], refused}, at most count (8) passages, best first. The Axiom Documentation's guides of applications the reader has not installed are not searched, unless all is true. Answered once; subscribe again for a new query.",
		Params:      json.RawMessage(`{"type":"object","properties":{"space":{"type":"string","description":"The space's id"},"query":{"type":"string","description":"What to look for"},"count":{"type":"integer","minimum":1,"maximum":20,"description":"How many passages, 8 by default"},"all":{"type":"boolean","description":"Also the documentation's guides of applications the reader has not installed (forge 170j-12)"}},"required":["space","query"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"space":"1797000000000000001","query":"refund policy"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Space, Query string
				Count        int
				All          bool
			}
			_ = json.Unmarshal(f.Params(), &p)
			f.Snapshot(Search(f.Context(), deps(), f.Args(), p.Space, p.Query, p.Count, p.All), live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}

// Search searches the space's attached Volumes for args' principal. The
// retrieval runs as the tenant's service, narrowed to those Volumes, once
// the principal's role in the space is checked: a guest holds no
// retrieval of their own.
func Search(ctx context.Context, d Deps, args features.ServiceArgs, space, query string, count int, all bool) Found {
	query = strings.TrimSpace(query)
	out := Found{Space: space, Query: query, Hits: []Hit{}}
	if len(query) > MaxQuery {
		query = query[:MaxQuery]
	}
	o, why := open(ctx, d, args.Principal, space)
	if o == nil {
		out.Refused = why
		return out
	}
	if query == "" || len(o.volumes) == 0 {
		return out
	}
	if d.Retrieval == nil {
		out.Refused = "search is not available here"
		return out
	}
	if count <= 0 || count > 20 {
		count = 8
	}
	ids := make([]uint64, 0, len(o.dirs))
	prefix := map[uint64]string{}
	vol := map[uint64]string{}
	titles := map[string]string{}
	var except []string
	for _, v := range o.volumes {
		titles[v.ID] = v.Title
	}
	for id, dir := range o.dirs {
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, n)
		prefix[n] = volumeservice.Rel(o.root, dir) + "/"
		vol[n] = id
		if !all {
			except = append(except, volumeservice.GuidePaths(volumeservice.Rel(o.root, dir), d.Guides.Under(ctx, args.Principal, dir))...)
		}
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(args.Principal.TenantID, "nexus"), Meta: args.Meta.WithFeature("nexus-library-search")}
	resp := d.Retrieval.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: as, Query: query, TopK: count, Sources: []string{"library"}, VolumeIDs: ids, ExceptPaths: except, Closed: true})
	if resp.Common.Code >= 300 {
		out.Refused = "the search failed: " + resp.Common.Message
		return out
	}
	for _, s := range resp.Segments {
		loc := s.Location
		id, ok := vol[loc.VolumeID]
		if !ok {
			continue // never outside the space's Volumes
		}
		path := strings.TrimPrefix(loc.Path, prefix[loc.VolumeID])
		out.Hits = append(out.Hits, Hit{Volume: id, Path: path, Title: titles[id] + " › " + named(path, loc), Heading: loc.Heading, Text: s.Text, StartLine: loc.StartLine, EndLine: loc.EndLine, Page: loc.Page, PageEnd: loc.PageEnd, Scan: loc.Scan})
	}
	return out
}

// named is a file as a hit's title names it, with the page of a PDF (forge
// 84b-3).
func named(path string, loc retrieval.Location) string {
	if span := loc.PageSpan(); span != "" {
		return path + ", " + span
	}
	return strings.TrimSuffix(strings.TrimSuffix(path, ".md"), ".doc.json")
}
