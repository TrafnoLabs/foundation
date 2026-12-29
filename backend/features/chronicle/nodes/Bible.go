package chroniclenodes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// The nodes over a writing project's story bible (forge 81b-1), which act
// as the run's principal: who reads the project's page reads its bible, and
// who writes the page changes it.
const (
	BibleID       = "chronicle.readBible"
	SaveEntryID   = "chronicle.saveEntry"
	DeleteEntryID = "chronicle.deleteEntry"
	LinkEntriesID = "chronicle.linkEntries"
	AddTypesID    = "chronicle.addTypes"
)

// newProject is how long Add story bible types waits for its project.
const newProject = 3 * time.Second

var bibleKinds = []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger, "ui.handler"}

// ContributeBible registers the story bible's nodes (forge 81b-1). Contribute
// calls it; what needs only these nodes calls it alone.
func ContributeBible(reg *extensions.Registry, service func() chronicleservice.Service) {
	projectPin := cognition.Pin{ID: "project", Name: "Project", Type: "string", Description: "The writing project's page id"}
	okPin := cognition.DataPin("ok", "OK", "bool", "Whether it worked")
	errorPin := cognition.DataPin("error", "Error", "string", "Why not, in plain words; empty when it worked")
	optional := func(id, name, typ, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: description}
	}
	then := cognition.ExecPin(cognition.Then, "")
	register := func(order int, t cognition.NodeType) {
		t.Order, t.Source, t.Category, t.Kinds = order, source, "Chronicle", bibleKinds
		t.Tags = append([]string{"story bible", "writing", "fiction"}, t.Tags...)
		cognition.Nodes.Register(reg, t)
	}
	// answered is a node's outputs for what the service said; its own
	// failure, not the person's, fails the run
	answered := func(c features.ServiceResponse, out cognition.Values) (cognition.Values, string, error) {
		if c.Code >= http.StatusInternalServerError {
			return nil, "", fmt.Errorf("the story bible: %s", c.Message)
		}
		out["ok"], out["error"] = c.Code < 300, ""
		if c.Code >= 300 {
			out["error"] = c.Message
		}
		return out, cognition.Then, nil
	}

	register(330, cognition.NodeType{
		Descriptor:  extensions.Descriptor{ID: BibleID},
		Title:       "Story bible",
		Description: "Reads a writing project's story bible as the run's principal: its entries (people, places, societies and whatever else it has), how they are linked, and its types. Found is false when the project is not one they read.",
		Example:     "Story bible of a book's project, to look up who a name belongs to",
		Tags:        []string{"entries", "characters"},
		Sample:      cognition.Values{"found": true, "write": true, "types": []any{}, "entries": []any{}, "links": []any{}, "offered": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{projectPin}, Out: []cognition.Pin{
			cognition.DataPin("found", "Found", "bool", "Whether they read such a project"),
			cognition.DataPin("write", "May change", "bool", "Whether they may change it"),
			cognition.DataPin("types", "Types", "json", "[{id, title, icon, description, fields, count}]"),
			cognition.DataPin("entries", "Entries", "json", "[{id, type, title, names, summary, fields, shown: [{id, name, text}], proposed}]"),
			cognition.DataPin("links", "Links", "json", "[{id, from, to, fromTitle, toTitle, kind, begins, ends, secret, revealed, note}]"),
			cognition.DataPin("offered", "Offered", "json", "The starter sets, each with the types the project lacks"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			resp := service().Bible(chronicleservice.BibleArgs{ServiceArgs: x.ServiceArgs, Scope: chronicle.ScopeProject + project})
			if resp.Common.Code >= http.StatusInternalServerError {
				return nil, "", fmt.Errorf("the story bible: %s", resp.Common.Message)
			}
			entries, err := chronicle.ActiveOnly(x.ServiceArgs, resp.Entries) // forge 16e
			if err != nil {
				return nil, "", fmt.Errorf("the story bible: %w", err)
			}
			resp.Entries = entries
			if chronicle.ClosedToAI(x.Context(), x.Principal.TenantID, chronicle.ScopeProject+project) {
				dataclass.Note(x.Context(), dataclass.Closed) // forge 81c-1
			}
			out := cognition.Values{}
			raw, _ := json.Marshal(resp.View())
			if err := json.Unmarshal(raw, (*map[string]any)(&out)); err != nil {
				return nil, "", err
			}
			out["found"] = resp.Common.Code == http.StatusOK
			return out, "", nil
		},
	})

	register(331, cognition.NodeType{
		Descriptor:  extensions.Descriptor{ID: SaveEntryID},
		Title:       "Save story bible entry",
		Description: "Makes an entry of a writing project's story bible, or with Entry changes that one, as the run's principal. Only what is given changes, and a field given as null is cleared, so two people at one entry do not undo each other. Accept makes a proposed entry part of the bible.",
		Example:     `Save story bible entry of type "character" named "Ada Okafor" from the words a writer selected`,
		Tags:        []string{"create", "update", "accept"},
		Effects:     true, External: true,
		Sample: cognition.Values{"id": "1", "ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{then, projectPin,
			optional("entry", "Entry", "string", "The entry to change, by id; empty makes one"),
			optional("type", "Type", "string", "Its type's id, such as character; needed for a new one"),
			optional("title", "Name", "string", "Its name; needed for a new one"),
			optional("summary", "Summary", "string", "One or two sentences"),
			optional("notes", "Notes", "string", "Everything else worth keeping, in Markdown"),
			optional("fields", "Fields", "json", "Its type's fields to change, by id"),
			optional("proposed", "Proposed", "bool", "Make a new one wait for a writer's yes"),
			optional("accept", "Accept", "bool", "Make a proposed entry part of the bible"),
		}, Out: []cognition.Pin{then, cognition.DataPin("id", "Id", "string", "The entry's id"), okPin, errorPin}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			fields := map[string]json.RawMessage{}
			if in["fields"] != nil {
				raw, _ := json.Marshal(in["fields"])
				if json.Unmarshal(raw, &fields) != nil {
					return answered(bad("the fields are not an object by field id"), cognition.Values{"id": ""})
				}
			}
			given := func(pin string) *string {
				if in[pin] == nil {
					return nil
				}
				s, _ := cognition.Get[string](in, pin)
				return &s
			}
			str := func(pin string) string { s, _ := cognition.Get[string](in, pin); return s }
			flag := func(pin string) bool { b, _ := cognition.Get[bool](in, pin); return b }
			scope := chronicle.ScopeProject + project
			if entry := str("entry"); entry != "" {
				id, failed := inProject(service(), x.ServiceArgs, scope, entry)
				if failed != nil {
					return answered(*failed, cognition.Values{"id": ""})
				}
				resp := service().Change(chronicleservice.ChangeArgs{ServiceArgs: x.ServiceArgs, ID: id, Type: given("type"), Title: given("title"),
					ShortSummary: given("summary"), FullSummary: given("notes"), Fields: fields, Accept: flag("accept")})
				return answered(resp.Common, cognition.Values{"id": entry})
			}
			for id, v := range fields {
				if string(v) == "null" {
					delete(fields, id)
				}
			}
			raw, _ := json.Marshal(fields)
			resp := service().Create(chronicleservice.CreateArgs{ServiceArgs: x.ServiceArgs, Proposed: flag("proposed"), EntryInput: chronicleservice.EntryInput{
				Type: str("type"), Title: str("title"), ShortSummary: str("summary"), FullSummary: str("notes"), Fields: raw, Scope: scope}})
			id := ""
			if resp.Common.Code < 300 {
				id = strconv.FormatUint(resp.Entry.ID, 10)
			}
			return answered(resp.Common, cognition.Values{"id": id})
		},
	})

	register(332, cognition.NodeType{
		Descriptor:  extensions.Descriptor{ID: DeleteEntryID},
		Title:       "Delete story bible entry",
		Description: "Deletes an entry of a writing project's story bible with its links, or dismisses a proposed one, as the run's principal.",
		Example:     "Delete story bible entry when a writer dismisses a proposal",
		Tags:        []string{"delete", "dismiss"},
		Effects:     true, External: true,
		Sample: cognition.Values{"ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{then, projectPin, cognition.DataPin("entry", "Entry", "string", "The entry's id")},
			Out: []cognition.Pin{then, okPin, errorPin}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			entry, _ := cognition.Get[string](in, "entry")
			id, failed := inProject(service(), x.ServiceArgs, chronicle.ScopeProject+project, entry)
			if failed != nil {
				return answered(*failed, cognition.Values{})
			}
			return answered(service().Delete(chronicleservice.DeleteArgs{ServiceArgs: x.ServiceArgs, ID: id}).Common, cognition.Values{})
		},
	})

	register(333, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LinkEntriesID},
		Title:      "Link story bible entries",
		Description: "Ties two entries of a writing project's story bible together, as the run's principal: From is Kind To (Ada, sister of, Ben). Details say from which scene to which it holds, whether the reader knows, and the scene where they learn it. " +
			`"reborn as" ties one life to the next: Ends is the scene the earlier life ends at and Begins the one the next begins at. With Link, changes or removes that link.`,
		Example: `Link story bible entries: from Ada to Ben, "allies", {begins: <scene 4>, ends: <scene 20>}`,
		Tags:    []string{"relationship", "reincarnation"},
		Effects: true, External: true,
		Sample: cognition.Values{"ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{then, projectPin,
			optional("from", "From", "string", "The first entry's id"), optional("to", "To", "string", "The second entry's id"),
			optional("kind", "Kind", "string", "How the first is tied to the second, in a few words"),
			optional("details", "Details", "json", "{begins?, ends?, secret?, revealed?, note?}: scenes by page id; given, they replace all of them"),
			optional("link", "Link", "string", "One link's id, to change or remove it"), optional("remove", "Remove", "bool", "Remove it"),
		}, Out: []cognition.Pin{then, okPin, errorPin}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			scope := chronicle.ScopeProject + project
			args := chronicleservice.LinkArgs{ServiceArgs: x.ServiceArgs}
			args.Kind, _ = cognition.Get[string](in, "kind")
			args.Remove, _ = cognition.Get[bool](in, "remove")
			if in["details"] != nil {
				raw, _ := json.Marshal(in["details"])
				var d struct {
					Begins, Ends, Revealed, Note string
					Secret                       bool
				}
				if json.Unmarshal(raw, &d) != nil {
					return answered(bad("the details are not {begins, ends, secret, revealed, note}"), cognition.Values{})
				}
				args.Details = &chronicleservice.LinkDetails{Begins: d.Begins, Ends: d.Ends, Secret: d.Secret, Revealed: d.Revealed, Note: d.Note}
			}
			if link, _ := cognition.Get[string](in, "link"); link != "" {
				id, err := strconv.ParseUint(link, 10, 64)
				if err != nil || id == 0 {
					return answered(bad("there is no such link"), cognition.Values{})
				}
				args.ID = id
			} else {
				for pin, to := range map[string]*uint64{"from": &args.FromID, "to": &args.ToID} {
					entry, _ := cognition.Get[string](in, pin)
					id, failed := inProject(service(), x.ServiceArgs, scope, entry)
					if failed != nil {
						return answered(*failed, cognition.Values{})
					}
					*to = id
				}
			}
			return answered(service().Link(args).Common, cognition.Values{})
		},
	})

	register(334, cognition.NodeType{
		Descriptor:  extensions.Descriptor{ID: AddTypesID},
		Title:       "Add story bible types",
		Description: "Gives a writing project's story bible a starter set's types (people, places, societies, clues and so on), as the run's principal: all of the set, or those named. Types it already has stay as they are.",
		Example:     `Add story bible types of the "fiction" starter when a book is started`,
		Tags:        []string{"starter", "types"},
		Effects:     true, External: true,
		Sample: cognition.Values{"ok": true, "error": ""},
		Pins: cognition.Pins{In: []cognition.Pin{then, projectPin,
			cognition.DataPin("starter", "Starter", "string", "The set's id: "+starterIDs()),
			optional("types", "Types", "json", "The types to add, by id; all of the set's when left out"),
		}, Out: []cognition.Pin{then, okPin, errorPin}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			starter, _ := cognition.Get[string](in, "starter")
			var types []string
			if in["types"] != nil {
				raw, _ := json.Marshal(in["types"])
				if json.Unmarshal(raw, &types) != nil {
					return answered(bad("the types are not a list of ids"), cognition.Values{})
				}
			}
			add := func() features.ServiceResponse {
				return service().CopyStarter(chronicleservice.CopyStarterArgs{ServiceArgs: x.ServiceArgs, Starter: starter, Scope: chronicle.ScopeProject + project, Types: types}).Common
			}
			resp := add()
			// A project its graph has just made may not be read yet
			for until := time.Now().Add(newProject); resp.Code == http.StatusNotFound && time.Now().Before(until); resp = add() {
				select {
				case <-x.Context().Done():
					return nil, "", x.Context().Err()
				case <-time.After(100 * time.Millisecond):
				}
			}
			return answered(resp, cognition.Values{})
		},
	})
}

// inProject is an entry's id once it is known to be the project's, so a
// graph never changes an entry of another book by a wrong id.
func inProject(s chronicleservice.Service, args features.ServiceArgs, scope, entry string) (uint64, *features.ServiceResponse) {
	missing := features.ServiceResponse{Code: http.StatusNotFound, Message: "there is no such entry"}
	id, err := strconv.ParseUint(entry, 10, 64)
	if err != nil || id == 0 {
		return 0, &missing
	}
	got := s.Get(chronicleservice.GetArgs{ServiceArgs: args, ID: id})
	if got.Common.Code >= 300 {
		return 0, &got.Common
	}
	if got.Entry.Scope != scope {
		return 0, &missing
	}
	return id, nil
}

func bad(message string) features.ServiceResponse {
	return features.ServiceResponse{Code: http.StatusBadRequest, Message: message}
}

func starterIDs() string {
	var ids []string
	for _, s := range chronicle.Starters {
		ids = append(ids, s.ID)
	}
	return strings.Join(ids, ", ")
}
