// Package records is the data model of applications (documentation/Records.md):
// entity types, defined by entity.* commands on the def stream, and, from
// Forge's part 3b, their records. This package holds the definitions'
// types, the field types and the checks every definition passes;
// records/entities holds the commands, projections and queries.
package records

import (
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Log is the records feature's logging and error builder.
var Log = logging.In("records")

// EntityType is a schema for records, such as Task or Customer. Records
// keep their values by field id, so renaming a field never touches them.
type EntityType struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"` // for a model: what a record of it is
	// Owner is what it belongs to: "app:<appId>", or "tenant" for a type
	// apps share, such as Customer.
	Owner      string  `json:"owner,omitempty"`
	TitleField string  `json:"titleField,omitempty"` // the field shown as a record's title
	Fields     []Field `json:"fields"`
	Indexes    []Index `json:"indexes"` // declared here, built from Forge's part 3d
	Access     Access  `json:"access"`  // declared here, enforced from Forge's part 3g
	// Storage is how its records are kept beyond the stream and the KV
	// projection (Forge's part 7k).
	Storage Storage `json:"storage,omitzero"`
	Version int     `json:"version"` // the published version it is; 0 before the first
	// Hidden is a deleted entity type: its records are kept, and
	// entity.restore brings it back with them.
	Hidden bool `json:"hidden,omitempty"`
	// UserDefined is a type a running app made after install (forge
	// 35c-1, entity.createUserDefined): a Docs database's properties. It
	// is owned by the app but part of no app version, so an upgrade leaves
	// it alone and app.describe and app.export do not list it; Parent is
	// the record that holds it, on whose path record.define decides who
	// may change it.
	UserDefined bool    `json:"userDefined,omitempty"`
	Parent      *Parent `json:"parent,omitempty"`
	// Own, when set, lets people add fields of their own to its records
	// (forge 57a, entity.own.*): the application says so, and what they may
	// be kept to. A published version holds them after its own fields; a
	// draft never does.
	Own *OwnRule `json:"own,omitempty"`
}

// OwnRule is how people may add fields of their own to an entity type
// (forge 57a).
type OwnRule struct {
	// By is the relation field an own field is kept to, such as a task's
	// project: a field then belongs to the projects it was added to. Empty
	// for fields of every record.
	By string `json:"by,omitempty"`
	// Max is the most shown at once, for each record of By when there is
	// one; MaxOwnFields when 0.
	Max int `json:"max,omitempty"`
}

// OwnField marks a field people added (forge 57a).
type OwnField struct {
	// In are the records of OwnRule.By it is used in; empty without a By.
	In []string `json:"in,omitempty"`
	// Made is the one of them it was first added to, whose administrators
	// may rename it wherever else it is used (forge 57e).
	Made string `json:"made,omitempty"`
}

// OwnPrefix begins the id of every field people add to an application's
// entity type, and of no field an application ships, so the two never meet.
const OwnPrefix = "own_"

// MaxOwnFields is the most own fields shown at once when the type names no
// number, and MaxOwnFieldsKept the most a type keeps in all, those of every
// project and the removed ones too: a large table has up to three columns
// for each, and a database only so many.
const (
	MaxOwnFields     = 100
	MaxOwnFieldsKept = 300
)

// Parent is the record holding a user-defined entity type (forge 35c-1),
// such as a Docs Database record.
type Parent struct {
	Entity string `json:"entity"`
	ID     string `json:"id"`
}

// Field is one field of an entity type. Which of the type-specific parts
// it uses depends on its Type (FieldTypes).
type Field struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Description string          `json:"description,omitempty"`
	Required    bool            `json:"required,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
	// Hidden is a removed field: its values are kept until a purge, and
	// restoring it shows them again.
	Hidden   bool            `json:"hidden,omitempty"`
	Options  []Option        `json:"options,omitempty"`  // enum, multiEnum
	Relation *Relation       `json:"relation,omitempty"` // relation
	Scale    *int            `json:"scale,omitempty"`    // decimal, money: digits after the point
	Currency string          `json:"currency,omitempty"` // money: an ISO 4217 code; any when empty
	Contract string          `json:"contract,omitempty"` // connection: only connections of types implementing it (id@version)
	Kind     string          `json:"kind,omitempty"`     // principal: the kind of principal its records define (agent, the default)
	Scope    string          `json:"scope,omitempty"`    // rank: the field whose value it orders within (a task's status); the whole type when empty
	MaxMB    int             `json:"maxMB,omitempty"`    // file: the largest file it takes, in place of the records section's maxFileMB (forge 74c-1)
	Format   string          `json:"format,omitempty"`   // text: what its value is, "url" (an address, shown with a button that opens it); any text when empty (forge 099-086)
	Items    *Field          `json:"items,omitempty"`    // list: what each item is (its id and name are not used)
	Fields   []Field         `json:"fields,omitempty"`   // object: its nested fields
	Schema   json.RawMessage `json:"schema,omitempty"`   // json: the JSON Schema its values follow
	Formula  string          `json:"formula,omitempty"`  // formula: an expression over the record's fields by id
	Rollup   *Rollup         `json:"rollup,omitempty"`   // rollup
	// Returns is the type of a formula's or rollup's values (number, text,
	// bool, decimal …), worked out when the entity type is published
	// (Resolve); Scale, Currency, Options and Relation then describe them
	// as they would a field of that type.
	Returns string `json:"returns,omitempty"`
	// Searchable puts the field's text in the records' full-text and
	// vector search (Records.md › Built in slice 24).
	Searchable bool `json:"searchable,omitempty"`
	// Own is set on a field people added to an application's entity type
	// (forge 57a); nil for those the type ships with.
	Own *OwnField `json:"own,omitempty"`
}

// FormatURL marks a text field that holds the address of a web page. The
// value is still any text, kept as typed: only how it is shown differs.
const FormatURL = "url"

// MaxFieldFileMB is the most a file field's maxMB may say.
const MaxFieldFileMB = 4096

// MaxFileMB is the largest file an upload for the entity type may be: the
// most any of its file fields takes, least (the records section's) for
// those that name no size of their own.
func (e EntityType) MaxFileMB(least int) int {
	for _, f := range e.Fields {
		if f.Type == "file" && !f.Hidden {
			least = max(least, f.MaxMB)
		}
	}
	return least
}

// Option is one choice of an enum or multiEnum field.
type Option struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Relation is where a relation field points.
type Relation struct {
	Entity  string `json:"entity"`            // the entity type; "user" is the tenant's users
	Many    bool   `json:"many,omitempty"`    // a list of records rather than one
	Inverse string `json:"inverse,omitempty"` // the field on Entity that points back
}

// Rollup is an aggregate over the records a relation field points to.
type Rollup struct {
	Relation  string `json:"relation"`        // the relation field's id
	Field     string `json:"field,omitempty"` // the related type's field; not needed to count
	Aggregate string `json:"aggregate"`       // Aggregates
}

// Aggregates are what a rollup can compute.
var Aggregates = []string{"count", "sum", "min", "max", "avg"}

// Index is a declared index over fields, in order.
type Index struct {
	ID     string   `json:"id"`
	Fields []string `json:"fields"`
	Unique bool     `json:"unique,omitempty"`
}

// Access is an entity type's row rules: an expression over the record and
// the principal per action (e.g. `record.owner == principal.user`), empty
// for no rule.
type Access struct {
	Read   string `json:"read,omitempty"`
	Create string `json:"create,omitempty"`
	Update string `json:"update,omitempty"`
	Delete string `json:"delete,omitempty"`
	// Commands, when set, are the only commands that may create, update or
	// delete its records (forge 55a: a ledger's lines, written only by
	// billing.entry.post): an installed app's <appId>.<name> (its draft
	// run's draft.<appId>.<name> too). The app's own principal and
	// services are not held to it; a plain record.create is refused.
	Commands []string `json:"commands,omitempty"`
	// Intake lets a form fill records that only Commands may make (forge
	// 60d-1): the form keeps what was answered, and the owning app makes
	// the record from it with its own command.
	Intake *Intake `json:"intake,omitempty"`
}

// Intake says what a form may ask for a record it does not make itself.
type Intake struct {
	// Fields are the fields an answer or a hidden value may fill.
	Fields []string `json:"fields,omitempty"`
	// Asked are those of Fields a form builder offers as questions.
	Asked []string `json:"asked,omitempty"`
	// Name and Email are the fields that say who sent the form; a public
	// form has to ask for one of them.
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
}

// WrittenBy reports whether a write decided for command may change a's
// records (Access.Commands).
func (a Access) WrittenBy(command string) bool {
	if len(a.Commands) == 0 {
		return true
	}
	command = strings.TrimPrefix(command, "draft.")
	for _, c := range a.Commands {
		if c == command {
			return true
		}
	}
	return false
}

// Storage is how an entity type's records are kept for queries: the KV
// projection alone (the default), or also a table in the tenant database
// that the query planner reads (Records.md › Built in slice 52).
type Storage struct {
	// Projection is "" for the KV projection alone, or ProjectionSQL.
	Projection string `json:"projection,omitempty"`
}

// ProjectionSQL projects an entity type's records into a table of the
// tenant database too: a large table, listed, counted and sorted by SQL.
const ProjectionSQL = "sql"

// Projections are the values Storage.Projection can have.
var Projections = []string{"", ProjectionSQL}

// SQL reports whether the entity type's records are projected into a table.
func (e EntityType) SQL() bool { return e.Storage.Projection == ProjectionSQL }

// UserEntity is the built-in entity type of the tenant's users, which
// relation fields may point to.
const UserEntity = "user"

// FieldByID is a field by id, hidden or not.
func (e EntityType) FieldByID(id string) (Field, int, bool) {
	for i, f := range e.Fields {
		if f.ID == id {
			return f, i, true
		}
	}
	return Field{}, -1, false
}

// Shipped is e without the fields people added to it (forge 57a): what its
// application defines.
func (e EntityType) Shipped() EntityType {
	fields := []Field{}
	for _, f := range e.Fields {
		if f.Own == nil {
			fields = append(fields, f)
		}
	}
	e.Fields = fields
	return e
}

// OwnFields are the fields people added to e, the removed ones too.
func (e EntityType) OwnFields() []Field {
	out := []Field{}
	for _, f := range e.Fields {
		if f.Own != nil {
			out = append(out, f)
		}
	}
	return out
}

// Visible is the fields that are not hidden.
func (e EntityType) Visible() []Field {
	out := []Field{}
	for _, f := range e.Fields {
		if !f.Hidden {
			out = append(out, f)
		}
	}
	return out
}
