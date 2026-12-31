// Package spacedocs is the collaboration room of a Nexus space's or
// channel's document (forge 68r-1): the document kind nexusDoc, {space} or
// {channel}; and (forge 170j-7) of a lesson's article, {lesson}, which its
// leads write together into its working copy (lessons.go). Whoever reads the space or channel joins its room; its
// editors (the space's owner and moderators, a channel's owner and its
// those its space lets (space.editDocument), the Nexus administrators and the tenant's Owner, and
// in the global tenant its Global spaces administrators) write, the rest
// read. A save is the Nexus app's space.saveDoc or channel.saveDoc,
// naming its writer, so the record keeps who changed it and when, and a
// plain-text copy for agents and the pinned line.
package spacedocs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

var log = logging.In("nexus").Tags("docs")

// DocumentKind is the rooms' kind: {space}, {channel} or {lesson}.
const DocumentKind = "nexusDoc"

const (
	appID         = "nexus"
	entitySpace   = "nexusSpace"
	entityChannel = "nexusChannel"
	// MaxDocBytes bounds a document: a space's rules, not a book
	MaxDocBytes = 256 << 10
)

// Deps are what the rooms read and write through.
type Deps struct {
	Records data.Deps
}

// Contribute registers the nexusDoc document kind.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	collabservice.DocumentKinds.Register(reg, collabservice.DocumentKind{
		Descriptor:  extensions.Descriptor{ID: DocumentKind, Source: "nexus"},
		Description: "A Nexus space's or channel's document: {space} or {channel}; read by whoever reads it, written by its owner and moderators. A forum has a blurb instead. Or a lesson's article, {lesson}: opened only by whoever may change the lesson, saved into its working copy, which nexus.lesson.publishChanges publishes.",
		Open: func(args features.ServiceArgs, ref json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return Open(args, deps(), ref)
		},
	})
}

type doc struct {
	deps   Deps
	tenant uint64
	entity string
	id     string
}

// Open opens the document ref names, {space} or {channel}, as args' principal reads it.
func Open(args features.ServiceArgs, d Deps, raw json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
	var ref struct{ Space, Channel, Lesson string }
	if err := json.Unmarshal(raw, &ref); err == nil && ref.Lesson != "" && ref.Space == "" && ref.Channel == "" {
		return openLesson(args, d, ref.Lesson)
	}
	if err := json.Unmarshal(raw, &ref); err != nil || (ref.Space == "") == (ref.Channel == "") || ref.Lesson != "" {
		return nil, args.Fail(http.StatusBadRequest, log.Code("bad_document").Errorf("a Nexus document is {space}, {channel} or {lesson}"))
	}
	x := &doc{deps: d, tenant: args.Principal.TenantID, entity: entitySpace, id: ref.Space}
	if ref.Channel != "" {
		x.entity, x.id = entityChannel, ref.Channel
	}
	if !live.ValidToken(x.id) {
		return nil, args.Fail(http.StatusBadRequest, log.Code("bad_document").Errorf("%q is no record id", x.id))
	}
	if d.Records.Bus == nil {
		return nil, args.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Errorf("Nexus documents are not available here"))
	}
	rec, failed := x.read(args)
	if failed != nil {
		return nil, failed
	}
	if x.entity == entityChannel && str(rec["style"]) == "forum" {
		return nil, args.Fail(http.StatusBadRequest, log.Code("forum_blurb").Public("a forum has a blurb, not a document").Errorf("channel %s is a forum", x.id))
	}
	return x, nil
}

// read reads the space or channel as args' principal, so its read rule
// decides who opens the room.
func (x *doc) read(args features.ServiceArgs) (data.Record, *features.ServiceResponse) {
	r, _, err := data.Get(args, x.deps.Records, x.entity, x.id)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, err)
	}
	if r == nil {
		return nil, args.Fail(http.StatusNotFound, log.Code("no_document").Public("there is no such space or channel").Errorf("%s %s is not there for %+v", x.entity, x.id, args.Principal))
	}
	return r, nil
}

func (x *doc) Key() string { return fmt.Sprintf("nexusDoc:%d:%s:%s", x.tenant, x.entity, x.id) }
func (x *doc) Name() string {
	return strings.TrimPrefix(x.entity, "nexus") + " " + x.id + "'s document"
}

// Access lets in whoever reads the record, and writes for its editors.
func (x *doc) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	if args.Principal.TenantID != x.tenant {
		return false, args.Fail(http.StatusNotFound, log.Code("no_document").Errorf("there is no such document"))
	}
	rec, failed := x.read(args)
	if failed != nil {
		return false, failed
	}
	return !MayEdit(args, x.entity, x.id, rec), nil
}

// Load is the document as a document file holds it, {format: 1, doc}.
func (x *doc) Load(args features.ServiceArgs) (string, error) {
	rec, failed := x.read(args)
	if failed != nil {
		return "", log.Code(failed.ErrorCode).Errorf("%s", failed.Message)
	}
	raw := rec["doc"]
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	out, _ := json.Marshal(map[string]any{"format": 1, "doc": raw})
	return string(out), nil
}

// Save stores the writer's document through the app's save command, with
// its plain text, naming the writer.
func (x *doc) Save(args features.ServiceArgs, text string) error {
	if len(text) > MaxDocBytes {
		return log.Code("too_big").Errorf("a space's document holds at most %d KB", MaxDocBytes>>10)
	}
	var env struct {
		Format int             `json:"format"`
		Doc    json.RawMessage `json:"doc"`
	}
	if err := json.Unmarshal([]byte(text), &env); err != nil || len(env.Doc) == 0 {
		return log.Code("bad_document").Errorf("a document room saves {format: 1, doc}")
	}
	var node prosemirror.Node
	if err := json.Unmarshal(env.Doc, &node); err != nil || node.Type != "doc" {
		return log.Code("bad_document").Errorf("a document is {type: doc, content}")
	}
	rec, failed := x.read(args)
	if failed != nil {
		return log.Code(failed.ErrorCode).Errorf("%s", failed.Message)
	}
	if !MayEdit(args, x.entity, x.id, rec) {
		return log.Code("read_only").Errorf("user %d may not change %s", args.Principal.UserID, x.Name())
	}
	command := "nexus.space.saveDoc"
	if x.entity == entityChannel {
		command = "nexus.channel.saveDoc"
	}
	a, _ := json.Marshal(map[string]any{"content": env.Doc, "text": plain(prosemirror.PlainText(node)), "by": strconv.FormatUint(args.Principal.UserID, 10)})
	app := features.ServiceArgs{Ctx: args.Context(), Principal: features.AppPrincipal(x.tenant, appID), Meta: args.Meta}
	res := x.deps.Records.Bus.Execute(bus.Request{ServiceArgs: app, ID: "nexusdoc-" + strconv.FormatUint(features.NewTSID(), 10), Type: command, Target: x.id, Args: a})
	if len(res.Problems) > 0 {
		return log.Code("save_refused").Errorf("%s", res.Problems[0].Message)
	}
	if res.Common.Code >= 300 {
		return log.Code(res.Common.ErrorCode).Errorf("%s", res.Common.Message)
	}
	return nil
}

// plain keeps the text agents and the pinned line read short.
func plain(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 8000 {
		s = s[:8000]
	}
	return s
}

// MayEdit tells whether args' principal edits a space's or channel's
// document (and its title or a forum's blurb): the record's owner, those
// its space lets (space.editDocument), the Nexus administrators and the
// tenant's Owner. A guest does only through their role in the space.
func MayEdit(args features.ServiceArgs, entity, id string, rec data.Record) bool {
	p := args.Principal
	ctx := args.Context()
	if p.Kind == features.PrincipalApp || p.Kind == features.PrincipalService {
		return true
	}
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return false
	}
	me := strconv.FormatUint(p.UserID, 10)
	if str(rec["owner"]) == me {
		return true
	}
	space := id
	if entity == entityChannel {
		space = str(rec["space"])
	}
	if space != "" && authz.May(ctx, p, "space.editDocument", space) {
		return true
	}
	if p.Guest {
		return false
	}
	// the tenant's Owner is the global tenant's administrator there
	return authz.HasRoleOf(ctx, p, "nexus", "admin", "tenant") || authz.IsOwner(ctx, p)
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.Trim(string(raw), `"`)
}
