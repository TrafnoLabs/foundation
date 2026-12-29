// Package chronicletools contributes Chronicle's tools
// (documentation/Tools.md): chronicle.search and chronicle.getEntry,
// which cite the entries they return, and chronicle.updateEntry, which asks
// first and keeps the summaries it replaces, to restore.
package chronicletools

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chroniclesteps "github.com/SgtFlame/foundation/backend/features/chronicle/steps"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// Deps are what the tools call, created after the registry.
type Deps struct {
	Retrieval retrievalservice.Service
	Entries   chronicleservice.Service
}

const source = "chronicle"

// Contribute registers the Chronicle tools.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "chronicle.search", Order: 200, Source: source},
		Title:       "Search Chronicles",
		Description: "Searches the user's Chronicles, their memory of people, projects, events and notes, by meaning and keywords. Returns the best entries, each with its id and a [n] to cite it by.",
		Input:       json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","minLength":1,"description":"What to look for"},"count":{"type":"integer","minimum":1,"maximum":20,"description":"How many entries, 5 by default"},"book":{"type":"string","description":"To look inside one book, series or other writing project the person names: its title or its page's id. Only it is searched then. Fiction is left out of every search that does not name it"}},"required":["query"]}`),
		Effect:      tools.EffectRead,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				Query string
				Count int
				Book  string
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			if args.Count == 0 {
				args.Count = 5
			}
			resp := deps().Retrieval.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: call.ServiceArgs, Query: args.Query, TopK: args.Count, Sources: []string{chroniclesteps.SourceID},
				Fiction: retrieval.FictionFrom(call.Context()), Book: args.Book})
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			content := map[string]any{"query": args.Query, "found": len(resp.Segments)}
			if note := retrieval.NoteOf(resp.Notes, resp.Segments); note != "" {
				content["note"] = note
			}
			return tools.Result{
				Content:  content,
				Segments: resp.Segments,
				Summary:  fmt.Sprintf("Found %d %s for *%s*", len(resp.Segments), map[bool]string{true: "Chronicle", false: "Chronicles"}[len(resp.Segments) == 1], strings.ReplaceAll(args.Query, "*", "")),
			}, nil
		},
	})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "chronicle.getEntry", Order: 210, Source: source},
		Title:       "Read a Chronicle",
		Description: "Reads one of the user's Chronicle entries in full: its type, title, summaries, full context, fields, parent and related entries.",
		Input:       json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","minLength":1,"description":"The entry's id, from chronicle.search or the context"}},"required":["id"]}`),
		Effect:      tools.EffectRead,
		Run: func(call tools.Call) (tools.Result, error) {
			id, err := entryID(call)
			if err != nil {
				return tools.Result{}, err
			}
			resp := deps().Entries.Get(chronicleservice.GetArgs{ServiceArgs: call.ServiceArgs, ID: id})
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			e := resp.Entry
			if err := mayGive(call, e); err != nil {
				return tools.Result{}, err
			}
			off, err := chronicle.SwitchedOff(call.ServiceArgs)
			if err != nil {
				return tools.Result{}, err
			}
			related := []string{}
			for _, l := range resp.Links {
				other := l.ToID
				if other == e.ID {
					other = l.FromID
				}
				if off[other] {
					continue
				}
				related = append(related, strconv.FormatUint(other, 10))
			}
			content := map[string]any{
				"id": strconv.FormatUint(e.ID, 10), "type": e.Type, "status": e.Status, "fields": json.RawMessage(orEmpty(e.Fields)),
				"fullContext": e.FullContext, "related": related,
			}
			if e.ParentID != 0 && !off[e.ParentID] {
				content["parentId"] = strconv.FormatUint(e.ParentID, 10)
			}
			seg := retrieval.Scored{Segment: retrieval.Segment{
				SourceID: chroniclesteps.SourceID, ID: strconv.FormatUint(e.ID, 10), Key: strconv.FormatUint(e.ID, 10),
				Title: e.Title, Text: e.Text(), Location: retrieval.Location{EntryID: e.ID},
			}, Reason: "chronicle.getEntry"}
			if retrieval.MarkFiction(call.Context(), e.TenantID, &seg, e.Scope); seg.Fiction != "" {
				content["fiction"] = "This is from the story “" + seg.Fiction + "”. " + fiction.Told
			}
			return tools.Result{Content: content, Segments: []retrieval.Scored{seg}, Summary: fmt.Sprintf("Read *%s*", strings.ReplaceAll(e.Title, "*", ""))}, nil
		},
	})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor:  extensions.Descriptor{ID: "chronicle.updateEntry", Order: 220, Source: source},
		Title:       "Update a Chronicle",
		Description: "Changes one of the user's Chronicle entries: its title, short summary, full summary or full context. Fields left out keep their value. Read the entry first, and keep what is still true. The user approves it first, and can restore the earlier summaries.",
		Input:       json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","minLength":1},"title":{"type":"string","minLength":1},"shortSummary":{"type":"string","description":"One or two sentences"},"fullSummary":{"type":"string","description":"The core facts, in markdown"},"fullContext":{"type":"string","description":"The detailed, raw record"}},"required":["id"]}`),
		Effect:      tools.EffectWrite,
		Run: func(call tools.Call) (tools.Result, error) {
			args, err := tools.Decode[struct {
				ID                                            string
				Title, ShortSummary, FullSummary, FullContext *string
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			id, err := entryID(call)
			if err != nil {
				return tools.Result{}, err
			}
			if args.Title == nil && args.ShortSummary == nil && args.FullSummary == nil && args.FullContext == nil {
				return tools.Result{}, errors.New("nothing to change: give at least one of title, shortSummary, fullSummary or fullContext")
			}
			d := deps()
			got := d.Entries.Get(chronicleservice.GetArgs{ServiceArgs: call.ServiceArgs, ID: id})
			if got.Common.Code >= 300 {
				return tools.Result{}, errors.New(got.Common.Message)
			}
			e := got.Entry
			if err := mayGive(call, e); err != nil {
				return tools.Result{}, err
			}
			change := chronicleservice.ChangeArgs{ServiceArgs: call.ServiceArgs, ID: id, RoundID: call.Meta.RoundID, ConversationID: call.Meta.ConversationID}
			var changed []string
			set := func(field **string, was string, to *string, name string) {
				if to != nil && *to != was {
					*field = to
					changed = append(changed, name)
				}
			}
			set(&change.Title, e.Title, args.Title, "title")
			set(&change.ShortSummary, e.ShortSummary, args.ShortSummary, "short summary")
			set(&change.FullSummary, e.FullSummary, args.FullSummary, "full summary")
			set(&change.FullContext, e.FullContext, args.FullContext, "full context")
			if len(changed) == 0 {
				return tools.Result{Content: map[string]any{"updated": false, "note": "The entry already says this."}, Summary: fmt.Sprintf("*%s* already said this", e.Title)}, nil
			}
			resp := d.Entries.Change(change)
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			return tools.Result{
				Content: map[string]any{"updated": true, "changed": changed},
				Summary: fmt.Sprintf("Updated the %s of *%s*", strings.Join(changed, ", "), strings.ReplaceAll(resp.Entry.Title, "*", "")),
			}, nil
		},
	})

	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "chronicle.proposeEntry", Order: 230, Source: source},
		Title:      "Propose a Chronicle",
		Description: "Proposes a new Chronicle entry, such as a story bible entry for a character, place or rule a chapter introduces (forge 35f-3): it waits in the person's Proposed list, used nowhere until they accept it. " +
			"type is an entry type id (chronicle.search shows the types in use: character, place, faction, object, magicRule, storyEvent in a story bible), scope project:<page> puts it in a writing project's bible, and fields are the type's fields by id. Search first, and propose only what the bible lacks.",
		Input: json.RawMessage(`{"type":"object","properties":{
  "type":{"type":"string","minLength":1,"description":"The entry type's id"},
  "title":{"type":"string","minLength":1,"description":"The entry's name, such as the character's"},
  "shortSummary":{"type":"string","description":"One or two sentences"},
  "fullSummary":{"type":"string","description":"The core facts, in markdown"},
  "fields":{"type":"object","description":"The type's fields by id, such as {\"age\": \"19\"}"},
  "scope":{"type":"string","description":"project:<page> for a writing project's story bible; empty for the person's own memory"}},
 "required":["type","title"]}`),
		Effect: tools.EffectWrite,
		// A proposal changes nothing until the person accepts it
		Asks: func(json.RawMessage) bool { return false },
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				Type, Title, ShortSummary, FullSummary, Scope string
				Fields                                        json.RawMessage
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			if err := openToAI(call, chronicle.Entry{Tenanted: db.TenantOf(call.Principal), Scope: strings.TrimSpace(a.Scope)}); err != nil {
				return tools.Result{}, err
			}
			fields := json.RawMessage("{}")
			if len(a.Fields) > 0 && string(a.Fields) != "null" {
				fields = a.Fields
			}
			resp := deps().Entries.Create(chronicleservice.CreateArgs{ServiceArgs: call.ServiceArgs, Proposed: true, EntryInput: chronicleservice.EntryInput{
				Type: strings.TrimSpace(a.Type), Title: strings.TrimSpace(a.Title), ShortSummary: a.ShortSummary, FullSummary: a.FullSummary,
				Fields: fields, Scope: strings.TrimSpace(a.Scope)}})
			if resp.Common.Code >= 300 {
				return tools.Result{}, errors.New(resp.Common.Message)
			}
			return tools.Result{Content: map[string]any{"proposed": strconv.FormatUint(resp.Entry.ID, 10), "status": resp.Entry.Status},
				Summary: fmt.Sprintf("Proposed *%s* for the Chronicles", strings.ReplaceAll(resp.Entry.Title, "*", ""))}, nil
		},
	})
}

// openToAI refuses an entry of a project closed to AI (forge 81c-1).
func openToAI(call tools.Call, e chronicle.Entry) error {
	if chronicle.ClosedToAI(call.Context(), e.TenantID, e.Scope) {
		return volumeservice.ErrClosed
	}
	return nil
}

// mayGive refuses an entry that is not for this call's model: one of a
// project closed to AI, or one switched off in the workspace (forge 16e).
func mayGive(call tools.Call, e chronicle.Entry) error {
	if err := openToAI(call, e); err != nil {
		return err
	}
	off, err := chronicle.SwitchedOff(call.ServiceArgs)
	if err != nil {
		return err
	}
	if off[e.ID] {
		return ErrSwitchedOff
	}
	return nil
}

// ErrSwitchedOff is what a tool says of an entry that is off in the
// workspace.
var ErrSwitchedOff = chronicle.ErrSwitchedOff

// entryID is a call's "id" argument as an entry ID.
func entryID(call tools.Call) (uint64, error) {
	args, err := tools.Decode[struct{ ID string }](call)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseUint(strings.TrimSpace(args.ID), 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%q is not an entry id", args.ID)
	}
	return id, nil
}

func orEmpty(fields string) string {
	if strings.TrimSpace(fields) == "" {
		return "{}"
	}
	return fields
}
