// Package chronicle is Chronicle memory (documentation/Chronicle.md):
// entries, kept per user as a tree of parents with related links between
// them, and what the conversation rounds did to them. chronicleservice
// edits the entries; the chronicle context provider runs stage 1 (context
// matching) for each round and the chronicle round follower the memory
// update after it, both through the step functions in chronicle/steps.
package chronicle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// Entry statuses.
const (
	StatusActive   = "active"
	StatusProposed = "proposed" // made by the memory update; not used until the user accepts it
)

// Entry is one memory entry, a Chronicle in the UI. Stage 1 reads its short
// summary; the reply gets its full summary, or its full context when that
// is short.
type Entry struct {
	db.Model
	db.Tenanted
	db.Owned
	Type         string `gorm:"index"` // a built-in EntryType ID
	Title        string
	ShortSummary string // one or two sentences
	FullSummary  string // the core facts, markdown
	FullContext  string // the raw, detailed payload
	Fields       string // JSON object: the type's fields, e.g. an event's date
	ParentID     uint64 `gorm:"index"` // 0 at the top of its type; checking an entry includes its parents
	Status       string `gorm:"index"` // StatusActive or StatusProposed
	Review       bool   // flagged for review: a round that made or changed it was 🚫 ignored
	IndexedHash  string // the Hash in the entries table; differs while the entry waits to be indexed
	// Shared is SharedTenant when the owner shares it with their tenant, and
	// SharedGlobal on the global tenant's copy of an approved global share.
	Shared string `gorm:"index"`
	// SourceID is the entry a global copy was made from.
	SourceID uint64 `gorm:"index"`
	// Scope is "" for the owner's own memory, or "project:<page>" for an
	// entry of a writing project, read by those who may read the page's
	// subtree too (forge 35f-6, ProjectAccess).
	Scope string `gorm:"index"`
	// Facts is its typed fields and links as text (forge 35f-6, Facts),
	// kept up to date by RefreshFacts, so the entries table finds them.
	Facts string
}

// FieldAliases is the field of a story bible's types that holds what else
// an entry is called (forge 81b-1).
const FieldAliases = "also_called"

// Names are what the entry goes by in a story: its title, then its other
// names, each once.
func (e Entry) Names() []string {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal([]byte(e.Fields), &fields)
	var also string
	_ = json.Unmarshal(fields[FieldAliases], &also)
	var out []string
	for _, n := range append([]string{e.Title}, strings.FieldsFunc(also, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })...) {
		n = strings.Join(strings.Fields(n), " ")
		if n != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, n) }) {
			out = append(out, n)
		}
	}
	return out
}

// Sharing (MultiTenant.md › Sharing Chronicles).
const (
	SharedTenant = "tenant" // other members of the owner's tenant use it at once
	SharedGlobal = "global" // a copy in the global tenant, once two moderators approve
)

// Text is what the entries table indexes and the reply reads: the title,
// the short summary, the typed fields and links (Facts), and the full
// summary, or the full context when there is no full summary.
func (e Entry) Text() string {
	body := e.FullSummary
	if strings.TrimSpace(body) == "" {
		body = e.FullContext
	}
	parts := []string{"# " + strings.TrimSpace(e.Title)}
	for _, p := range []string{e.ShortSummary, e.Facts, body} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Hash identifies Text and whether the entry is shared, so an unchanged
// entry is not written to the entries table again.
func (e Entry) Hash() string {
	text := e.Text()
	if e.Shared != "" {
		text += "\x00shared"
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

// HashWith is the hash an entry is stored under when embedded by model
// (forge 64f-3), so a new embedding model embeds every entry again; with
// no model it is Hash.
func (e Entry) HashWith(model string) string {
	if model == "" {
		return e.Hash()
	}
	return e.Hash() + "@" + model
}

// Indexed reports whether the entries table holds the entry as it now is.
func (e Entry) Indexed() bool {
	return e.IndexedHash == e.Hash() || strings.HasPrefix(e.IndexedHash, e.Hash()+"@")
}

// Link kinds. A parent is Entry.ParentID, not a link.
const LinkRelated = "related"

// LinkReborn joins one life to the next (forge 81b-1), each an entry of its
// own: FromID the earlier, ToID the later.
const LinkReborn = "reborn as"

// EntryLink is an edge of the memory graph besides the parent tree:
// stage 1 sees an active entry's linked entries as candidates.
type EntryLink struct {
	db.Model
	db.Tenanted
	db.Owned
	FromID uint64 `gorm:"index"`
	ToID   uint64 `gorm:"index"`
	Kind   string
	// Scope is the project both entries are in ("project:<page>", forge
	// 81b-1), whose readers see the link; "" for the owner's own.
	Scope string `gorm:"index"`
	// Begins and Ends are the scenes (page ids) from which and until which
	// the link holds, "" for all along: allies in chapter 4, enemies by
	// chapter 20. Of a LinkReborn, Ends is where the earlier life ends and
	// Begins where the next begins.
	Begins string
	Ends   string
	// Secret marks what the reader does not know at first; Revealed is the
	// scene where they learn it, "" while the author has not said.
	Secret   bool
	Revealed string
	Note     string
}

// Round actions.
const (
	ActionCreated = "created"
	ActionUpdated = "updated"
)

// EntryRound records a round that created or updated an entry: the entry's
// "linked conversation rounds".
type EntryRound struct {
	db.Model
	db.Tenanted
	EntryID        uint64 `gorm:"index"`
	RoundID        uint64 `gorm:"index"`
	ConversationID uint64
	Action         string
	// Previous is the entry's short and full summaries before an update,
	// as JSON, so a change the user rejects can be undone.
	Previous string
}

// Share statuses: a global share needs a moderator of the owner's tenant,
// then a global moderator.
const (
	SharePending        = "pending"
	ShareTenantApproved = "tenantApproved"
	ShareApproved       = "approved"
	ShareRejected       = "rejected"
	ShareWithdrawn      = "withdrawn"
)

// ChronicleShare is a request to share an entry with the global tenant. It
// keeps what the owner asked to share, so moderators approve what they
// read; the approved copy is made from it.
type ChronicleShare struct {
	db.Model
	db.Tenanted // the owner's tenant
	db.Owned
	EntryID      uint64 `gorm:"index"`
	Status       string `gorm:"index"`
	OwnerName    string
	Type         string
	Title        string
	ShortSummary string
	FullSummary  string
	Note         string // the owner's reason, or a moderator's on rejecting
	TenantBy     uint64 // the tenant moderator who approved or rejected
	TenantAt     *time.Time
	GlobalBy     uint64 // the global moderator
	GlobalAt     *time.Time
	CopyID       uint64 // the global tenant's copy, once approved
}

// Models are the chronicle feature's tables, for db.Migrate.
func Models() []any {
	return []any{&Entry{}, &EntryLink{}, &EntryRound{}, &ChronicleShare{}, &TypeDef{}}
}

// Owned is the principal's own entries, links or rounds of entries, those
// they made in a project included; entries to change are Editable's.
func Owned(gdb *gorm.DB, p features.Principal) *gorm.DB {
	return gdb.Scopes(db.InTenant(p.TenantID)).Where("owner_id = ?", p.UserID)
}

// Visible is the entries the principal may use: their own, those shared
// with their tenant, and the global tenant's but the copies of their own.
// A project's entries (forge 35f-6) are VisibleTo those who may read it.
func Visible(gdb *gorm.DB, p features.Principal) *gorm.DB {
	return VisibleTo(gdb, p, nil)
}

// Editable is the entries or links the principal may change: their own
// memory, and those of projects, the scopes WritableProjects gave (forge
// 81b-1). A project's belong to it, whoever made them.
func Editable(gdb *gorm.DB, p features.Principal, projects []string) *gorm.DB {
	return gdb.Where("tenant_id = ? AND ((owner_id = ? AND (scope = '' OR scope IS NULL)) OR scope IN ?)", p.TenantID, p.UserID, append([]string{"-"}, projects...))
}

// LinksOf is the links the principal sees: between their own entries, and
// between those of projects, the scopes ReadableProjects gave.
func LinksOf(gdb *gorm.DB, p features.Principal, projects []string) *gorm.DB {
	return Editable(gdb, p, projects)
}

// VisibleTo is Visible with the entries of projects, the scopes
// ReadableProjects gave for the principal.
func VisibleTo(gdb *gorm.DB, p features.Principal, projects []string) *gorm.DB {
	return gdb.Where("(tenant_id = ? AND ((owner_id = ? AND (scope = '' OR scope IS NULL)) OR shared = ? OR scope IN ?)) OR (tenant_id = ? AND shared = ? AND owner_id <> ?)",
		p.TenantID, p.UserID, SharedTenant, append([]string{"-"}, projects...), features.GlobalTenantID, SharedGlobal, p.UserID)
}

// WithAncestors is ids followed by every ancestor of theirs not already
// among them, nearest first; parents are looked up in byID. A cycle stops
// the walk.
func WithAncestors(ids []uint64, byID map[uint64]Entry) []uint64 {
	seen := make(map[uint64]bool, len(ids))
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range ids {
		for parent := byID[id].ParentID; parent != 0 && !seen[parent]; parent = byID[parent].ParentID {
			if _, ok := byID[parent]; !ok {
				break
			}
			seen[parent] = true
			out = append(out, parent)
		}
	}
	return out
}
