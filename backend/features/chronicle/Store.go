package chronicle

import "context"

// Row is one entry as the entries table keeps it.
type Row struct {
	EntryID  uint64
	TenantID uint64
	OwnerID  uint64
	Shared   bool   // other members may find it (and everyone, in the global tenant)
	Scope    string // "project:<page>" for a project's entry (forge 35f-6)
	Hash     string
	Title    string
	Text     string
	Model    string    // the embedding model of Vector
	Vector   []float32 // nil when the entry could not be embedded: it is found by keywords only
}

// Match is a search result, best first.
type Match struct {
	EntryID uint64
	Hash    string
	Title   string
	Text    string
	Scope   string // a project's story bible (project:<page>); empty for a person's memory
}

// Owner narrows a search to one user's entries and those shared with them
// in that tenant; OthersOnly keeps only the shared entries of others (the
// global tenant, which holds copies of the user's own).
type Owner struct {
	TenantID   uint64
	UserID     uint64
	OthersOnly bool
	// Projects are the project scopes whose entries are found too (forge
	// 35f-6, ReadableProjects).
	Projects []string
	// Except are entries left out by id: those switched off in the
	// workspace the search is made in (forge 16e, SwitchedOff).
	Except []uint64
	// ProjectsOnly finds those of Projects alone (forge 77g-8: a search that
	// names a book).
	ProjectsOnly bool
}

// Store keeps the active entries' text for keyword (BM25) search and their
// embeddings for vector search (LanceDB's entries table in serve, beside
// the index's chunks).
type Store interface {
	Dimensions() int
	// Put makes row the entry's whole content.
	Put(ctx context.Context, row Row) error
	Delete(ctx context.Context, entryID uint64) error
	// Hashes are the hashes of the embedded entries, by entry ID.
	Hashes(ctx context.Context) (map[uint64]string, error)
	// VectorSearch returns the owner's k entries nearest to vector, best first.
	VectorSearch(ctx context.Context, owner Owner, vector []float32, k int) ([]Match, error)
	// KeywordSearch returns the owner's k entries best matching query by BM25, best first.
	KeywordSearch(ctx context.Context, owner Owner, query string, k int) ([]Match, error)
}

// Settler is a Store with a table per embedding model (forge 099-073).
type Settler interface {
	// Settle drops the entries of other models than the one named.
	Settle(ctx context.Context, model string, dimensions int) error
}
