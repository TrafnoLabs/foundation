package knowledge

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	retrievalcontext "github.com/SgtFlame/foundation/backend/features/retrieval/context"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	retrievalsettings "github.com/SgtFlame/foundation/backend/features/retrieval/settings"
)

// Where a search looks, by the names a person would use.
const (
	InVolumes    = "volumes"
	InChronicles = "chronicles"
	InGuides     = "guides"
	InRecords    = "records"
)

var places = []string{InVolumes, InChronicles, InGuides, InRecords}

// DefaultsID is the section of a person's RAG Search settings.
const DefaultsID = "chat.context.defaults." + retrievalcontext.ID

// SearchArgs are knowledge.search's.
type SearchArgs struct {
	Query  string   `json:"query"`
	In     []string `json:"in,omitempty"`
	Preset string   `json:"preset,omitempty"`
	Words  *int     `json:"words_or_meaning,omitempty"` // Lexical ↔ Semantic
	Memory *int     `json:"memory_or_files,omitempty"`  // Chronicle ↔ Library
	Count  int      `json:"count,omitempty"`
	Volume string   `json:"volume,omitempty"`
	Book   string   `json:"book,omitempty"`
	// Settings are the connection's own, in place of the chat's.
	Settings *Settings `json:"settings,omitempty"`
}

// Found is what a search gives.
type Found struct {
	How      string    `json:"how"`
	Passages []Passage `json:"passages"`
	Notes    []string  `json:"notes,omitempty"`
}

// Passage is one piece of text found.
type Passage struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Where  string `json:"where,omitempty"` // "lines 3 to 10", "page 14"
	Text   string `json:"text"`
	Read   string `json:"read,omitempty"` // what knowledge.read takes for the whole of it
	Link   string `json:"link,omitempty"` // the workbench: link that opens it
}

// Search looks for a.Query in what args' principal may read.
func Search(args features.ServiceArgs, d Deps, reg *extensions.Registry, a SearchArgs) (Found, error) {
	return search(args, d, reg, a, narrowing{})
}

// narrowing is what a search nobody asked for leaves out more.
type narrowing struct {
	noGuides bool
	keep     func(retrieval.Scored) bool // nil keeps every one
	most     int                         // passages; 0 is as many as were found
}

func search(args features.ServiceArgs, d Deps, reg *extensions.Registry, a SearchArgs, n narrowing) (Found, error) {
	if d.Retrieval == nil || d.Config == nil {
		return Found{}, errors.New("knowledge cannot be searched here")
	}
	rules, err := policy(args, d)
	if err != nil {
		return Found{}, err
	}
	for _, in := range a.In {
		if !slices.Contains(places, in) {
			return Found{}, fmt.Errorf("there is nowhere called %q to look: in takes %s", in, strings.Join(places, ", "))
		}
	}
	if a.Count < 0 || a.Count > MostKept {
		return Found{}, errors.New("count is from 1 to 20")
	}
	for name, dial := range map[string]*int{"words_or_meaning": a.Words, "memory_or_files": a.Memory} {
		if dial != nil && (*dial < -5 || *dial > 5) {
			return Found{}, fmt.Errorf("%s is from -5 to 5", name)
		}
	}
	defaults, on, err := chatSettings(args, d, reg)
	if err != nil {
		return Found{}, err
	}
	if s := a.Settings; s != nil {
		if err := s.Check(); err != nil {
			return Found{}, err
		}
		defaults.LexicalSemantic, defaults.ChronicleLibrary, defaults.TopK = s.LexicalSemantic, s.ChronicleLibrary, s.TopK
		chat := on
		on = nil
		for _, src := range retrieval.Sources.All(reg) { // one no control names, such as an app's, is as in chat
			if _, named := kept[src.ID]; named && s.Searches(src.ID) || !named && slices.Contains(chat, src.ID) {
				on = append(on, src.ID)
			}
		}
	}
	dials := retrieval.Dials{LexicalSemantic: a.Words, ChronicleLibrary: a.Memory}
	if a.Count > 0 {
		dials.TopK = &a.Count
	}
	presets, err := presetsFor(args, d, &dials, a.Preset)
	if err != nil {
		return Found{}, err
	}
	o := retrieval.Resolve(dials, presets, defaults)
	o.TopK = passages(o.TopK)

	req := retrievalservice.RetrieveArgs{ServiceArgs: args, Query: a.Query, LexicalSemantic: o.LexicalSemantic, ChronicleLibrary: o.ChronicleLibrary, TopK: o.TopK,
		Fiction: retrieval.FictionFrom(args.Context()), Book: strings.TrimSpace(a.Book)}
	if d.Unchecked != nil {
		req.ExceptVolumeIDs = d.Unchecked(args)
	}
	names, err := look(args, d, reg, a, on, n.noGuides, &req)
	if err != nil {
		return Found{}, err
	}
	out := Found{Passages: []Passage{}}
	if len(req.Sources) == 0 {
		out.How = "Nothing was searched: there are no guides here."
		return out, nil
	}
	resp := d.Retrieval.Retrieve(req)
	if resp.Common.Code >= 300 {
		return Found{}, errors.New(resp.Common.Message)
	}
	out.How = how(req, resp.VectorSkipped, names)
	if resp.VectorSkipped && req.LexicalSemantic > -5 {
		out.Notes = append(out.Notes, "Only the words could be searched for: searching by meaning did not work, which needs an AI key or credits in this tenant. Try other words for the same thing before saying there is nothing.")
	}
	kept, ruled := segmentsLetOut(resp.Segments, rules.KeptFromPrograms)
	if ruled > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d of what was found is left out: a rule of this tenant keeps data of its class from AI outside the business.", ruled))
	}
	if n.keep != nil {
		kept = slices.DeleteFunc(kept, func(s retrieval.Scored) bool { return !n.keep(s) })
	}
	if n.most > 0 && len(kept) > n.most {
		kept = kept[:n.most]
	}
	size := 0
	for i, s := range kept {
		if size += len(s.Text); size > MaxText && i > 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("%d more passages were found and left out for their length: ask for fewer, or search for something narrower.", len(kept)-i))
			kept = kept[:i]
			break
		}
		out.Passages = append(out.Passages, passage(i+1, s))
	}
	if note := retrieval.NoteOf(resp.Notes, kept); note != "" {
		out.Notes = append(out.Notes, note)
	}
	return out, nil
}

// segmentsLetOut are the passages no rule keeps in, and how many one does.
func segmentsLetOut(found []retrieval.Scored, keptIn func(dataclass.Class) bool) ([]retrieval.Scored, int) {
	var out []retrieval.Scored
	for _, s := range found {
		if !keptIn(s.Class) {
			out = append(out, s)
		}
	}
	return out, len(found) - len(out)
}

// chatSettings are how the person's chat searches: its options, and the
// sources it searches, never the web's.
func chatSettings(args features.ServiceArgs, d Deps, reg *extensions.Registry) (retrieval.Options, []string, error) {
	raw, err := d.Config.Resolved(args, DefaultsID)
	if err != nil {
		return retrieval.Options{}, nil, log.Wrapf(err, "the search settings cannot be read")
	}
	s, err := config.Read[retrievalcontext.Settings](d.Config, args, DefaultsID)
	if err != nil {
		return retrieval.Options{}, nil, log.Wrapf(err, "the search settings cannot be read")
	}
	var on []string
	for _, src := range retrieval.Sources.All(reg) {
		searched, set := s.Sources[src.ID]
		if !set {
			searched = !src.Optional || src.InChat
		}
		if searched && src.ID != "web" {
			on = append(on, src.ID)
		}
	}
	return retrievalcontext.OptionsOf(raw), on, nil
}

// presetsFor finds the preset named, by its id or title, and sets it on
// dials; it refuses one that is not there with those there are.
func presetsFor(args features.ServiceArgs, d Deps, dials *retrieval.Dials, name string) ([]retrieval.Preset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	set, err := config.Read[retrievalsettings.Presets](d.Config, args, retrievalsettings.PresetsID)
	if err != nil {
		return nil, log.Wrapf(err, "the presets cannot be read")
	}
	var there []string
	for _, p := range set.Presets {
		if strings.EqualFold(p.ID, name) || strings.EqualFold(p.Title, name) {
			dials.Preset = p.ID
			return []retrieval.Preset{{ID: p.ID, LexicalSemantic: p.LexicalSemantic, ChronicleLibrary: p.ChronicleLibrary, TopK: p.TopK}}, nil
		}
		there = append(there, fmt.Sprintf("%s (%s)", p.ID, p.Title))
	}
	if len(there) == 0 {
		return nil, fmt.Errorf("there is no preset %q: this person has none", name)
	}
	return nil, fmt.Errorf("there is no preset %q: there are %s", name, strings.Join(there, ", "))
}

// look decides what req searches, and gives its names for a person.
func look(args features.ServiceArgs, d Deps, reg *extensions.Registry, a SearchArgs, on []string, noGuides bool, req *retrievalservice.RetrieveArgs) ([]string, error) {
	const library, chronicle, records = "library", "chronicle", "records"
	if req.Book != "" { // the book alone, wherever the workspace has its Volume
		req.ExceptVolumeIDs = nil
		if len(a.In) == 0 || slices.Contains(a.In, InVolumes) {
			req.Sources = append(req.Sources, library)
		}
		if len(a.In) == 0 || slices.Contains(a.In, InChronicles) {
			req.Sources = append(req.Sources, chronicle)
		}
		if len(req.Sources) == 0 {
			return nil, errors.New("a book is looked for in Libraries and Chronicles")
		}
		return []string{"the book “" + req.Book + "”"}, nil
	}
	if strings.TrimSpace(a.Volume) != "" {
		if len(a.In) > 0 && !slices.Contains(a.In, InVolumes) && !slices.Contains(a.In, InGuides) {
			return nil, errors.New("a Library is looked in with in: volumes")
		}
		v, err := volumeNamed(args, d, a.Volume)
		if err != nil {
			return nil, err
		}
		id, _ := strconv.ParseUint(v.ID, 10, 64)
		req.Sources, req.VolumeIDs, req.ExceptVolumeIDs = []string{library}, []uint64{id}, nil
		names := []string{"the Library " + v.Name}
		if slices.Contains(a.In, InChronicles) {
			req.Sources, names = append(req.Sources, chronicle), append(names, "Chronicles")
		}
		if slices.Contains(a.In, InRecords) {
			req.Sources, names = append(req.Sources, records), append(names, "records")
		}
		return names, nil
	}
	guides := volumeservice.GlobalIDs(d.Root)
	if !volumeservice.MayReadGlobal(args.Principal) {
		guides = nil
	}
	volumes, withGuides := slices.Contains(a.In, InVolumes), slices.Contains(a.In, InGuides)
	if len(a.In) == 0 {
		// The guides are always looked in, since "how do I" must be answered
		// for who has no files, or keeps their own out of chat
		volumes, withGuides = slices.Contains(on, library), !noGuides
		req.Sources = slices.DeleteFunc(slices.Clone(on), func(id string) bool { return id == library })
	} else {
		if slices.Contains(a.In, InChronicles) {
			req.Sources = append(req.Sources, chronicle)
		}
		if slices.Contains(a.In, InRecords) {
			req.Sources = append(req.Sources, records)
		}
	}
	withGuides = withGuides && len(guides) > 0
	var names []string
	if volumes {
		names = append(names, "Libraries")
	}
	for _, id := range req.Sources {
		names = append(names, titleOf(reg, id))
	}
	if withGuides {
		names = append(names, "Axiom's guides")
	}
	switch {
	case volumes && !withGuides:
		req.ExceptVolumeIDs = append(slices.Clone(req.ExceptVolumeIDs), guides...)
	case !volumes && withGuides:
		req.VolumeIDs = guides
	}
	if volumes || withGuides {
		req.Sources = append(req.Sources, library)
	}
	return names, nil
}

func titleOf(reg *extensions.Registry, id string) string {
	switch id {
	case "chronicle":
		return "Chronicles"
	case "records":
		return "records"
	}
	for _, s := range retrieval.Sources.All(reg) {
		if s.ID == id && s.Title != "" {
			return s.Title
		}
	}
	return id
}

// volumeNamed is the Volume a person names: by its name, its path or its id.
func volumeNamed(args features.ServiceArgs, d Deps, name string) (kblive.Volume, error) {
	name = strings.Trim(strings.TrimSpace(name), "/")
	all := append(kblive.Readable(args.Context(), args.Principal, kbservice.RootFor(d.Root, args.Principal)), kblive.Global(d.Root, args.Principal)...)
	var match []kblive.Volume
	var there []string
	for _, v := range all {
		if v.ID == name || strings.EqualFold(v.Path, name) {
			return v, nil
		}
		if strings.EqualFold(v.Name, name) {
			match = append(match, v)
		}
		there = append(there, v.Name)
	}
	switch {
	case len(match) == 1:
		return match[0], nil
	case len(match) > 1:
		paths := make([]string, len(match))
		for i, v := range match {
			paths[i] = v.Path
		}
		return kblive.Volume{}, fmt.Errorf("several Libraries are called %q: name one by its path, %s", name, strings.Join(paths, " or "))
	case len(there) == 0:
		return kblive.Volume{}, fmt.Errorf("there is no Library %q: none here may be searched", name)
	}
	more := ""
	if len(there) > 40 {
		there, more = there[:40], " and others"
	}
	return kblive.Volume{}, fmt.Errorf("there is no Library %q that may be searched: there are %s%s", name, strings.Join(there, ", "), more)
}

// how says how a search was made, for the person as much as the model.
func how(req retrievalservice.RetrieveArgs, onlyWords bool, names []string) string {
	by := "words and meaning alike"
	switch l := req.LexicalSemantic; {
	case l == -5 || onlyWords:
		by = "words alone"
	case l == 5:
		by = "meaning alone"
	case l < 0:
		by = "words more than meaning"
	case l > 0:
		by = "meaning more than words"
	}
	out := "Searched " + listed(names) + " by " + by
	if slices.Contains(req.Sources, "chronicle") && len(req.Sources) > 1 {
		if req.ChronicleLibrary < 0 {
			out += ", Chronicles first"
		} else if req.ChronicleLibrary > 0 {
			out += ", files first"
		}
	}
	return out + fmt.Sprintf(", up to %d passages.", req.TopK)
}

func listed(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func passage(n int, s retrieval.Scored) Passage {
	return Passage{Number: n, Title: s.Title, Where: where(s.Location), Text: s.Text, Read: readOf(s.Location), Link: linkOf(s.Location)}
}

// where a passage is in what it is from; its title names that.
func where(l retrieval.Location) string {
	switch {
	case l.Page > 0:
		return l.PageSpan()
	case l.StartLine > 0 && l.EndLine > l.StartLine:
		return fmt.Sprintf("lines %d to %d", l.StartLine, l.EndLine)
	case l.StartLine > 0:
		return fmt.Sprintf("line %d", l.StartLine)
	case l.EntryID != 0:
		return "a Chronicle"
	case l.Entity != "":
		return fmt.Sprintf("a record of %s, id %s", l.Entity, l.RecordID)
	}
	return ""
}

const (
	pagePrefix      = "page:"
	chroniclePrefix = "chronicle:"
	docsPage        = "docsPage"
)

// readOf is what Read takes for the whole of what a passage is from.
func readOf(l retrieval.Location) string {
	switch {
	case l.Entity == docsPage && l.RecordID != "":
		return pagePrefix + l.RecordID
	case l.EntryID != 0:
		return chroniclePrefix + strconv.FormatUint(l.EntryID, 10)
	}
	return l.Path
}

// linkOf is the workbench: link that opens a place.
func linkOf(l retrieval.Location) string {
	switch {
	case l.Link != "":
		return l.Link
	case l.EntryID != 0:
		return "workbench:chronicle/" + strconv.FormatUint(l.EntryID, 10)
	case l.Path == "":
		return ""
	case l.Page > 0:
		return fmt.Sprintf("workbench:file/%s?page=%d", url.PathEscape(l.Path), l.Page)
	case l.StartLine > 0:
		return fmt.Sprintf("workbench:volumeFile/%s?line=%d", url.PathEscape(l.Path), l.StartLine)
	}
	return "workbench:volumeFile/" + url.PathEscape(l.Path)
}
