package chronicleservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Service keeps the principal's Chronicle entries (Chronicle.md): a tree of
// parents per type, related links, and the rounds that made or changed
// them. Every active entry is kept in the entries table, embedded when an
// embedder is available, so retrieval's chronicle source can find it.
// Entries are private to their owner until they share them: with their
// tenant at once, or with the global tenant once a moderator of their
// tenant and a global moderator approve (MultiTenant.md › Sharing
// Chronicles). Others may read a shared entry but never change it.
type Service interface {
	List(args ListArgs) ListResponse
	Get(args GetArgs) GetResponse
	Create(args CreateArgs) EntryResponse
	Update(args UpdateArgs) EntryResponse
	// Change changes only what is given of an entry (forge 81b-1), so
	// people working on one do not undo each other. Only Go code calls it.
	Change(args ChangeArgs) EntryResponse
	Delete(args DeleteArgs) DeleteResponse
	Link(args LinkArgs) LinkResponse
	Types(args TypesArgs) TypesResponse
	// Bible is a project's entries, links and types (forge 81b-1), for the
	// writing app (features/manuscript/story) and the graphs that read it. Only Go code
	// calls it.
	//svc:idempotent
	Bible(args BibleArgs) BibleResponse
	// SaveType makes or changes an entry type of the tenant or of a
	// project (forge 35f-6); DeleteType removes one no entry uses, and
	// CopyStarter copies a starter set's types into a scope.
	SaveType(args SaveTypeArgs) SaveTypeResponse
	DeleteType(args DeleteTypeArgs) DeleteTypeResponse
	CopyStarter(args CopyStarterArgs) TypesResponse
	Reindex(args ReindexArgs) ReindexResponse
	// ForgetProject deletes a project's entries, links and types for good
	// (forge 81e-3), once the page it belonged to is deleted for good. Only
	// a service principal may, so only Go code calls it.
	//svc:idempotent
	ForgetProject(args ForgetProjectArgs) ForgetProjectResponse
	// Keep writes the entry an app keeps of something of its own (forge
	// 394g-1: Story Desk's maps; 394f-1: looks), known by Key, or with Gone deletes it.
	// Only a service principal may, so only Go code calls it; nobody
	// changes such an entry by hand (chronicle.Kept).
	//svc:idempotent
	Keep(args KeepArgs) EntryResponse
	// Share shares one of the principal's entries with Target: "tenant" at
	// once, "global" as a request for moderators, "" to stop sharing (which
	// withdraws a request and removes an approved global copy).
	Share(args ShareArgs) ShareResponse
	// Shares lists the principal's global share requests, or with Queue the
	// requests waiting for them to moderate.
	Shares(args SharesArgs) SharesResponse
	// Moderate approves or rejects a request at its stage: a moderator of
	// the owner's tenant first, then a global moderator, whose approval
	// copies the entry into the global tenant. Nobody moderates their own,
	// and the two approvals come from two people.
	Moderate(args ModerateArgs) ModerateResponse
	// The memory operations are what Chronicle's steps read and change
	// (chronicle.Memory) when they run in a process without the tenant
	// database (forge 21d-2). Only Go code calls them.
	//svc:idempotent
	MemoryEntries(args MemoryEntriesArgs) MemoryEntriesResponse
	//svc:idempotent
	MemoryLinks(args MemoryLinksArgs) MemoryLinksResponse
	//svc:idempotent
	MemoryActive(args MemoryActiveArgs) MemoryActiveResponse
	MemoryApply(args MemoryApplyArgs) MemoryApplyResponse
	//svc:idempotent
	MemoryFlag(args MemoryFlagArgs) MemoryFlagResponse
	// MemoryOff tells which entries of the tenant's memory a workspace's
	// switches put off (forge 16e, chronicle.OffIn). Only the server asks.
	MemoryOff(args MemoryOffArgs) MemoryOffResponse
}

type MemoryEntriesArgs struct {
	features.ServiceArgs
	Visible  bool
	Statuses []string
}

type MemoryEntriesResponse struct {
	Common  features.ServiceResponse
	Entries []chronicle.Entry
}

type MemoryLinksArgs struct {
	features.ServiceArgs
	Hubs []uint64
}

type MemoryLinksResponse struct {
	Common features.ServiceResponse
	Links  []chronicle.EntryLink
}

type MemoryActiveArgs struct {
	features.ServiceArgs
	RoundID uint64
}

type MemoryActiveResponse struct {
	Common  features.ServiceResponse
	Entries []uint64
}

type MemoryApplyArgs struct {
	features.ServiceArgs
	Update chronicle.MemoryUpdate
}

type MemoryApplyResponse struct {
	Common   features.ServiceResponse
	Updated  []chronicle.Entry
	Proposed []chronicle.Entry
}

type MemoryOffArgs struct {
	features.ServiceArgs
	Switches chronicle.Switches
}

type MemoryOffResponse struct {
	Common  features.ServiceResponse
	Entries []uint64
}

type MemoryFlagArgs struct {
	features.ServiceArgs
	RoundID uint64
}

type MemoryFlagResponse struct {
	Common features.ServiceResponse
}

type ShareArgs struct {
	features.ServiceArgs
	ID     uint64
	Target string // chronicle.SharedTenant, chronicle.SharedGlobal, or "" to stop
	Note   string // why, for the moderators
}

type ShareResponse struct {
	Common features.ServiceResponse
	Entry  chronicle.Entry
	Share  *chronicle.ChronicleShare // the global request, when one was made
}

type SharesArgs struct {
	features.ServiceArgs
	Queue bool
}

type SharesResponse struct {
	Common features.ServiceResponse
	Shares []chronicle.ChronicleShare // newest first
}

type ModerateArgs struct {
	features.ServiceArgs
	ShareID uint64
	Approve bool
	Note    string // a reason, on rejecting
}

type ModerateResponse struct {
	Common features.ServiceResponse
	Share  chronicle.ChronicleShare
}

// ListArgs lists the principal's entries, proposed ones included, then the
// active entries shared with them.
type ListArgs struct {
	features.ServiceArgs
}

type ListResponse struct {
	Common  features.ServiceResponse
	Entries []chronicle.Entry // by type, then title
	Links   []chronicle.EntryLink
}

type GetArgs struct {
	features.ServiceArgs
	ID uint64
}

type GetResponse struct {
	Common features.ServiceResponse
	Entry  chronicle.Entry
	Links  []chronicle.EntryLink // to and from the entry
	Rounds []LinkedRound         // newest first
}

// LinkedRound is a round that created or updated the entry.
type LinkedRound struct {
	chronicle.EntryRound
	Text              string // the round's message, cut short
	ConversationTitle string
}

// EntryInput is what the user edits of an entry.
type EntryInput struct {
	Type         string
	Title        string
	ShortSummary string
	FullSummary  string
	FullContext  string
	Fields       json.RawMessage // a JSON object matching the type's Fields schema; empty is {}
	ParentID     uint64          // 0 at the top of its type
	// Scope is "" for the owner's own memory or "project:<page>" for a
	// project's story bible (forge 35f-6), which its readers find and its
	// writers change too.
	Scope string
}

type CreateArgs struct {
	features.ServiceArgs
	EntryInput
	// Proposed makes it a proposed entry, not used until the person
	// accepts it (forge 35f-3: chronicle.proposeEntry, a writer mode's
	// story bible proposal); Go only
	Proposed bool
	// ID, when set, is the id it gets, and DryRun only works out the entry
	// it would be, storing nothing (forge 77g-6: a change previewed before
	// it is made); Go only
	ID     uint64
	DryRun bool
}

// UpdateArgs replaces what the user edits of an entry. Accept makes a
// proposed entry active; Reviewed clears its review flag.
type UpdateArgs struct {
	features.ServiceArgs
	ID uint64
	EntryInput
	Accept   bool
	Reviewed bool
	// RoundID, when set, is the chat round making the change (the
	// chronicle.updateEntry tool): it is linked to the entry with the
	// summaries before, so they can be restored.
	RoundID        uint64
	ConversationID uint64
}

// ChangeArgs changes what is given of an entry: a nil leaves its part as
// it is, and a field given as null is cleared.
type ChangeArgs struct {
	features.ServiceArgs
	ID                                                  uint64
	Type, Title, ShortSummary, FullSummary, FullContext *string
	ParentID                                            *uint64
	Fields                                              map[string]json.RawMessage
	// As UpdateArgs'
	Accept, Reviewed        bool
	RoundID, ConversationID uint64
	// As CreateArgs'
	DryRun bool
}

type EntryResponse struct {
	Common features.ServiceResponse
	Entry  chronicle.Entry
}

// DeleteArgs deletes an entry, or dismisses a proposed one. Its children
// move up to its parent (but its look, which goes with it), and its links go
// with it.
type DeleteArgs struct {
	features.ServiceArgs
	ID uint64
}

type DeleteResponse struct {
	Common features.ServiceResponse
}

// BibleArgs names a project, "project:<page>".
type BibleArgs struct {
	features.ServiceArgs
	Scope string
}

type BibleResponse struct {
	Common  features.ServiceResponse
	Write   bool                  // the principal may change it
	Entries []chronicle.Entry     // by type, then title; proposed ones too for its writers
	Links   []chronicle.EntryLink // between its entries
	Types   []chronicle.EntryType // the project's own
}

// LinkArgs links two entries as related, or unlinks them with Remove.
// Links have no direction. ID names one link in place of its ends (forge
// 81b-1), to change or remove it.
type LinkArgs struct {
	features.ServiceArgs
	ID     uint64
	FromID uint64
	ToID   uint64
	Remove bool
	// Kind is "related" (the default, without direction) or a typed link
	// read from FromID to ToID, such as "sister of" (forge 35f-6).
	Kind string
	// Details, when given, replace all of the link's; the same two may be
	// linked twice in one way when the links begin at different scenes.
	Details *LinkDetails
}

// LinkDetails are when a link holds and what the reader knows of it (forge
// 81b-1); chronicle.EntryLink says what each means.
type LinkDetails struct {
	Begins, Ends string
	Secret       bool
	Revealed     string
	Note         string
}

type LinkResponse struct {
	Common features.ServiceResponse
	Links  []chronicle.EntryLink // to and from FromID, after the change
}

// TypesArgs lists the built-in types, the tenant's and those of the
// projects the principal reads (forge 35f-6), with the starter sets.
type TypesArgs struct {
	features.ServiceArgs
}

type TypesResponse struct {
	Common   features.ServiceResponse
	Types    []chronicle.EntryType
	Starters []chronicle.Starter
}

// SaveTypeArgs makes or replaces the type Type.ID in Type.Scope: its
// title, icon, description, RecordFields and ParentTypes.
type SaveTypeArgs struct {
	features.ServiceArgs
	Type chronicle.EntryType
}

type SaveTypeResponse struct {
	Common   features.ServiceResponse
	Type     chronicle.EntryType
	Problems []live.Problem // why it was refused (400 invalid_type)
}

type DeleteTypeArgs struct {
	features.ServiceArgs
	ID    string
	Scope string
}

type DeleteTypeResponse struct {
	Common features.ServiceResponse
}

// CopyStarterArgs copies a starter set's types into Scope, leaving types
// the scope already has.
type CopyStarterArgs struct {
	features.ServiceArgs
	Starter string
	Scope   string
	// Types are the ones to copy, by id; all of the set's when empty.
	Types []string
}

// ReindexArgs brings the entries table up to date: the entries named, or
// with none named every entry whose text changed or was never embedded.
// Background work (serve's start) runs it for every tenant.
type ReindexArgs struct {
	features.ServiceArgs
	EntryIDs []uint64
	Scope    string // only a project's entries, which the principal may change (forge 81c-1)
	Force    bool   // embed every entry again; only background work may
}

type ReindexResponse struct {
	Common  features.ServiceResponse
	Indexed int    // entries written to the table
	Problem string // why some of them could not be embedded, when trying again may help
}

// KeepArgs is an entry an app keeps in a project (EntryInput.Scope), of a
// type chronicle.Kept names.
type KeepArgs struct {
	features.ServiceArgs
	EntryInput
	Key string // what it is of, for the app: the same key is the same entry
	// ParentKey is the entry kept above it, by its key.
	ParentKey string
	Gone      bool
}

// ForgetProjectArgs names a project, project:<page>, of the principal's
// tenant.
type ForgetProjectArgs struct {
	features.ServiceArgs
	Scope string
}

type ForgetProjectResponse struct {
	Common  features.ServiceResponse
	Entries int // how many were deleted
}

// ReindexAll embeds every tenant's entries that are missing or were embedded
// by another model, or all with force; the error is why some still have no
// vector.
func ReindexAll(ctx context.Context, s Service, force bool) error {
	resp := s.Reindex(ReindexArgs{ServiceArgs: features.BackgroundArgs(ctx), Force: force})
	if resp.Common.Code >= 300 {
		return errors.New(resp.Common.Message)
	}
	if resp.Problem != "" {
		return errors.New(resp.Problem)
	}
	return nil
}
