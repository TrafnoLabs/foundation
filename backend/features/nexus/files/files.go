// Package files is the files of Nexus messages (forge 68v-1,
// documentation/Nexus.md › Changed in forge 68v-1): who may attach and open
// them, which kinds and sizes are taken, what a tenant's guests may store,
// and the removal of the bytes no message holds. Their content is in the
// tenant's object store with every record's files (records/files) and is
// written there as it arrives, never sent in a message.
package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/records/files/kind"
)

var log = logging.In("nexus").Tags("files")

const (
	entityMessage = "nexusMessage"
	entityDraft   = "nexusPostDraft"
	entityChannel = "nexusChannel"
	entityMember  = "nexusMember"
	entitySpace   = "nexusSpace"

	// MaxFile and MaxPerMessage are what a message takes (question 24).
	MaxFile       = 25 << 20
	MaxPerMessage = 10
)

// Accepted are the kinds of files a message takes (question 24): pictures,
// screen recordings, documents and books; no archives, and nothing a browser runs.
var Accepted = []string{
	"image/png", "image/jpeg", "image/gif", "image/webp",
	"video/mp4", "video/webm", "video/quicktime",
	"application/pdf", "text/plain", "text/csv",
	kind.ByExtension[".docx"], kind.ByExtension[".xlsx"], kind.ByExtension[".pptx"],
	kind.EPUB, // a book, read in Axiom (forge 81n-1)
}

// Settings are the Nexus app's settings for guests' files (question 25).
type Settings struct {
	PerHour *int `json:"guestFilesPerHour"`
	MB      *int `json:"guestFilesMB"`
	AllGB   *int `json:"guestsFilesGB"`
}

// Limits are Settings with their defaults filled in, in bytes.
type Limits struct {
	PerHour             int
	PerGuest, AllGuests int64
}

func (s Settings) limits() Limits {
	or := func(v *int, def int) int64 {
		if v == nil {
			return int64(def)
		}
		return int64(*v)
	}
	return Limits{PerHour: int(or(s.PerHour, 30)), PerGuest: or(s.MB, 250) << 20, AllGuests: or(s.AllGB, 5) << 30}
}

// Deps are what the files need.
type Deps struct {
	Records data.Deps
	// Files is the tenants' object stores.
	Files        recordsfiles.Files
	JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	Settings     func(ctx context.Context, tenant uint64) Settings
	Now          func() time.Time // the clock; time.Now when nil
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

func (d Deps) limits(ctx context.Context, tenant uint64) Limits {
	if d.Settings == nil {
		return Settings{}.limits()
	}
	return d.Settings(ctx, tenant).limits()
}

// refusal is an answer for the person, not a failure.
type refusal struct {
	status        int
	code, message string
	retry         time.Duration
}

func (r refusal) Error() string { return r.message }

// Refused gives the words of an error that says no for good, such as a file
// of a kind no message takes; any other may be tried again.
func Refused(err error) (string, bool) {
	var r refusal
	if errors.As(err, &r) {
		return r.message, true
	}
	return "", false
}

var errNoFile = refusal{status: 404, code: "file_not_found", message: "There is no such file."}

var errNoChannel = refusal{status: 404, code: "channel_not_found", message: "There is no such channel, or you are not in it."}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "nexus")}
}

// read is a record as the service reads it; nil when there is none.
func (d Deps) read(ctx context.Context, tenant uint64, entity, id string) (data.Record, error) {
	if id == "" {
		return nil, nil
	}
	r, _, err := data.Get(service(ctx, tenant), d.Records, entity, id)
	return r, err
}

func text(r data.Record, field string) string {
	raw := r[field]
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.Trim(string(raw), `"`)
}

func yes(r data.Record, field string) bool { return string(r[field]) == "true" }

// spaceOf is the space whose roles decide over a channel's files; empty for
// a channel of no space and a direct conversation, where being in it
// decides (question 23).
func spaceOf(channel data.Record) string {
	if text(channel, "kind") == "direct" {
		return ""
	}
	if s := text(channel, "space"); s != "null" {
		return s
	}
	return ""
}

// mayAttach is question 23: a person in the channel, whose role in its
// space lets them attach files.
func (d Deps) mayAttach(ctx context.Context, p features.Principal, channel string) error {
	ch, err := d.read(ctx, p.TenantID, entityChannel, channel)
	if err != nil {
		return err
	}
	if ch == nil {
		return errNoChannel
	}
	m, err := d.read(ctx, p.TenantID, entityMember, channel+"-"+strconv.FormatUint(p.UserID, 10))
	if err != nil {
		return err
	}
	if m == nil {
		return errNoChannel
	}
	if yes(ch, "archived") {
		return refusal{status: 409, code: "archived", message: "The channel is archived."}
	}
	if s := spaceOf(ch); s != "" && !authz.May(ctx, p, "space.attach", s) {
		return refusal{status: authz.Status, code: "access_denied", message: "Your role in this space does not let you attach files."}
	}
	return nil
}

// bookFile refuses a book attached as a file in a space for authors (forge
// 81n-3), where books are shared from the writing app, which only somebody
// whose tenant has it can do, and which their author can take back.
func (d Deps) bookFile(ctx context.Context, tenant uint64, channel string) error {
	ch, err := d.read(ctx, tenant, entityChannel, channel)
	if err != nil || ch == nil {
		return err
	}
	s, err := d.read(ctx, tenant, entitySpace, spaceOf(ch))
	if err != nil || s == nil || !yes(s, "authors") {
		return err
	}
	return refusal{status: 403, code: "books_from_app", message: "Books are not attached as files here: their authors share them from Story Desk, under Publish."}
}

// Upload keeps a file a person attaches in a channel, to be named by the
// message they then post. size is what the browser says it is, taken out of
// a guest's allowance before anything is stored.
func (d Deps) Upload(ctx context.Context, p features.Principal, channel, name string, size int64, r io.Reader) (records.FileRef, error) {
	none := records.FileRef{}
	if p.Kind != features.PrincipalUser {
		return none, errNoChannel
	}
	if err := d.mayAttach(ctx, p, channel); err != nil {
		return none, err
	}
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	if name == "" || name == "." || len(name) > 255 {
		return none, refusal{status: 400, code: "bad_file_name", message: "Choose a file with a name."}
	}
	tooLarge := refusal{status: 413, code: "file_too_large", message: fmt.Sprintf("%s is larger than %s.", name, sizeText(MaxFile))}
	if size > MaxFile {
		return none, tooLarge
	}
	head := make([]byte, kind.Head)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return none, err
	}
	head = head[:n]
	if n == 0 {
		return none, refusal{status: 400, code: "empty_file", message: name + " is empty."}
	}
	t := kind.Of(name, head)
	if !slices.Contains(Accepted, t) || strings.HasPrefix(t, "text/") && kind.Markup(name, head) {
		return none, refusal{status: 415, code: "file_kind", message: name + " cannot be attached: pictures, screen recordings, PDF, text, CSV, Office files and EPUB books can."}
	}
	if t == kind.EPUB {
		if err := d.bookFile(ctx, p.TenantID, channel); err != nil {
			return none, err
		}
	}
	kv, err := d.bucketOf(ctx, p.TenantID, true)
	if err != nil {
		return none, err
	}
	now := d.now()
	if p.Guest {
		if err := reserve(ctx, kv, d.limits(ctx, p.TenantID), p.UserID, size, now); err != nil {
			return none, err
		}
	}
	undo := func(id string) {
		c := context.WithoutCancel(ctx)
		if id != "" {
			_ = d.Files.Delete(c, p.TenantID, id)
		}
		if p.Guest {
			_ = release(c, kv, p.UserID, size)
		}
	}
	// at most what was reserved is stored
	ref, err := d.Files.Put(ctx, p.TenantID, p.UserID, name, t, io.MultiReader(bytes.NewReader(head), r), max(size, 1))
	if errors.Is(err, data.ErrTooLarge) {
		undo("")
		return none, tooLarge
	}
	if err != nil {
		undo("")
		return none, err
	}
	raw, _ := json.Marshal(entry{FileRef: ref, Channel: channel, User: p.UserID, Guest: p.Guest, At: now, Next: now.Add(neverPosted)})
	if _, err := kv.Create(ctx, fileKey(ref.ID), raw); err != nil {
		undo(ref.ID)
		return none, err
	}
	return ref, nil
}

// Open is a message's file for someone who reads the message and whose role
// in its space lets them open files.
func (d Deps) Open(ctx context.Context, p features.Principal, message, file string) (io.ReadCloser, records.FileRef, error) {
	if _, err := d.may(ctx, p, message, file); err != nil {
		return nil, records.FileRef{}, err
	}
	content, ref, ok, err := d.Files.Open(ctx, p.TenantID, file)
	if err != nil {
		return nil, ref, err
	}
	if !ok {
		return nil, ref, errNoFile
	}
	return content, ref, nil
}

// may gives a message's file to someone who may open it.
func (d Deps) may(ctx context.Context, p features.Principal, message, file string) (records.FileRef, error) {
	none := records.FileRef{}
	args := features.ServiceArgs{Ctx: ctx, Principal: p}
	e, problems := data.Entity(args, d.Records.Projections, entityMessage)
	if problems != nil {
		return none, errNoFile
	}
	// the type's own grant first: Find applies the row rules alone
	if !authz.Check(ctx, p, "record.read", records.Resource(p, entityMessage)).Allowed {
		return none, errNoFile
	}
	id, _ := json.Marshal(message)
	res, err := data.Find(args, d.Records, data.Query{Entity: entityMessage, Where: map[string]json.RawMessage{"_id": id}, Limit: 1})
	if err != nil || len(res.Records) == 0 || yes(res.Records[0], "deleted") {
		return none, errNoFile
	}
	f, _, ok := e.FieldByID("files")
	if !ok {
		return none, errNoFile
	}
	refs := records.FilesOf(f, res.Records[0]["files"])
	at := slices.IndexFunc(refs, func(x records.FileRef) bool { return x.ID == file })
	if at < 0 {
		return none, errNoFile
	}
	if err := (Guard{func() Deps { return d }}).OpenFile(args, d.Records, entityMessage, res.Records[0]); err != nil {
		return none, err
	}
	return refs[at], nil
}

// Guard holds messages' files to the same rules wherever they are set or
// opened (data.GuardFiles): post, a raw record command, another record.
type Guard struct{ Deps func() Deps }

// SetFiles: a message takes at most ten files, uploaded for its channel by
// someone who may still attach there; a file uploaded for a message goes on
// no other record, since its bytes go with the message.
func (g Guard) SetFiles(args features.ServiceArgs, _ data.Deps, entity string, r data.Record, refs, added []records.FileRef) error {
	d, ctx, p := g.Deps(), args.Context(), args.Principal
	if entity == entityMessage && len(refs) > MaxPerMessage {
		return refusal{message: fmt.Sprintf("a message takes at most %d files", MaxPerMessage)}
	}
	channel := text(r, "channel")
	for _, ref := range added {
		if entity == entityMessage && ref.ContentType == kind.EPUB {
			if err := d.bookFile(ctx, p.TenantID, channel); err != nil {
				return err
			}
		}
		e, ok, err := d.entryOf(ctx, p.TenantID, ref.ID)
		switch {
		case err != nil:
			return err
		case !ok && entity == entityMessage && p.Guest:
			return refusal{message: "attach the file again: it was not uploaded for this channel"}
		case !ok:
			continue
		case entity != entityMessage:
			return refusal{message: ref.Name + " was attached to a message, and is removed with it; upload it again to keep it here"}
		case e.Channel != channel:
			return refusal{message: "attach the file again: it was uploaded for another channel"}
		case e.FileRef != ref:
			return refusal{message: "set the file's reference as its upload gave it"}
		}
	}
	if entity == entityMessage && p.Kind == features.PrincipalUser {
		if err := d.mayAttach(ctx, p, channel); err != nil {
			return err
		}
	}
	return nil
}

// OpenFile: a message's files are opened by those whose role in its space
// lets them (space.openFiles).
func (g Guard) OpenFile(args features.ServiceArgs, _ data.Deps, entity string, r data.Record) error {
	if entity != entityMessage || args.Principal.Kind != features.PrincipalUser {
		return nil
	}
	ch, err := g.Deps().read(args.Context(), args.Principal.TenantID, entityChannel, text(r, "channel"))
	if err != nil {
		return err
	}
	if s := spaceOf(ch); s != "" && !authz.May(args.Context(), args.Principal, "space.openFiles", s) {
		return refusal{status: authz.Status, code: "access_denied", message: "Your role in this space does not let you open files."}
	}
	return nil
}
