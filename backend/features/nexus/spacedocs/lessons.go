package spacedocs

import (
	"encoding/json"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

const (
	entityMessage = "nexusMessage"
	// EntityLessonDraft is a lesson's working copy, its id the lesson's.
	EntityLessonDraft = "nexusLessonDraft"
	// MaxLessonBytes bounds a lesson's article.
	MaxLessonBytes = 1 << 20
)

// lessonDoc is a lesson's article as its leads write it together (forge
// 170j-7): the room loads the lesson's working copy, else its published
// article, and saves into the working copy, which readers never see;
// nexus.lesson.publishChanges puts it in the lesson.
type lessonDoc struct {
	deps   Deps
	tenant uint64
	id     string
}

func openLesson(args features.ServiceArgs, d Deps, id string) (collabservice.Document, *features.ServiceResponse) {
	if !live.ValidToken(id) {
		return nil, args.Fail(http.StatusBadRequest, log.Code("bad_document").Errorf("%q is no record id", id))
	}
	if d.Records.Bus == nil {
		return nil, args.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Errorf("Nexus documents are not available here"))
	}
	x := &lessonDoc{deps: d, tenant: args.Principal.TenantID, id: id}
	if _, _, failed := x.read(args); failed != nil {
		return nil, failed
	}
	return x, nil
}

// read reads the lesson and its channel as args' principal: a lesson they
// may not see is no lesson.
func (x *lessonDoc) read(args features.ServiceArgs) (lesson, channel data.Record, failed *features.ServiceResponse) {
	missing := func() *features.ServiceResponse {
		return args.Fail(http.StatusNotFound, log.Code("no_document").Public("there is no such lesson").Errorf("lesson %s is not there for %+v", x.id, args.Principal))
	}
	r, _, err := data.Get(args, x.deps.Records, entityMessage, x.id)
	if err != nil {
		return nil, nil, args.Fail(http.StatusInternalServerError, err)
	}
	if r == nil || str(r["lessonKind"]) == "" || truthy(r["deleted"]) {
		return nil, nil, missing()
	}
	c, _, err := data.Get(args, x.deps.Records, entityChannel, str(r["channel"]))
	if err != nil {
		return nil, nil, args.Fail(http.StatusInternalServerError, err)
	}
	if c == nil {
		return nil, nil, missing()
	}
	return r, c, nil
}

func (x *lessonDoc) Key() string  { return fmt.Sprintf("nexusDoc:%d:lesson:%s", x.tenant, x.id) }
func (x *lessonDoc) Name() string { return "lesson " + x.id + "'s article" }

// Access lets in only whoever may change the lesson: a reader is refused
// the room, since it holds what is not published yet.
func (x *lessonDoc) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	if args.Principal.TenantID != x.tenant {
		return false, args.Fail(http.StatusNotFound, log.Code("no_document").Errorf("there is no such document"))
	}
	lesson, channel, failed := x.read(args)
	if failed != nil {
		return false, failed
	}
	if !MayEditLesson(args, lesson, channel) {
		return false, args.Fail(http.StatusForbidden, log.Code("lesson_readers").Public("only the lesson's author, its channel's owner and its space's moderators write its article").Errorf("user %d may not write lesson %s", args.Principal.UserID, x.id))
	}
	return false, nil
}

// behind tells whether a working copy without changes of its own is older
// than the article: nexus.lesson.update wrote the article since (forge
// 77b-3), and the room must not bring the old one back.
func behind(wc, lesson data.Record) bool {
	if truthy(wc["changed"]) {
		return false
	}
	edited, err := time.Parse(time.RFC3339, str(lesson["editedAt"]))
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, str(wc["at"]))
	return err != nil || !edited.Before(at.Truncate(time.Second))
}

// Load is the working copy, unless the article is newer, else the published article, as a document
// file holds it, {format: 1, doc}.
func (x *lessonDoc) Load(args features.ServiceArgs) (string, error) {
	lesson, _, failed := x.read(args)
	if failed != nil {
		return "", log.Code(failed.ErrorCode).Errorf("%s", failed.Message)
	}
	wc, _, err := data.Get(args, x.deps.Records, EntityLessonDraft, x.id)
	if err != nil {
		return "", err
	}
	var raw json.RawMessage
	if wc != nil && hasDoc(wc["body"]) && !behind(wc, lesson) {
		raw = wc["body"]
	} else if doc, ok := Published(lesson); ok {
		raw, _ = json.Marshal(doc)
	}
	if len(raw) == 0 {
		return "", nil
	}
	out, _ := json.Marshal(map[string]any{"format": 1, "doc": raw})
	return string(out), nil
}

// Save keeps the writer's article as the lesson's working copy through the
// app's lessonDraft.save, naming the writer, with its Markdown and whether
// it differs from the published article.
func (x *lessonDoc) Save(args features.ServiceArgs, text string) error {
	if len(text) > MaxLessonBytes {
		return log.Code("too_big").Errorf("a lesson's article holds at most %d KB", MaxLessonBytes>>10)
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
	lesson, channel, failed := x.read(args)
	if failed != nil {
		return log.Code(failed.ErrorCode).Errorf("%s", failed.Message)
	}
	if !MayEditLesson(args, lesson, channel) {
		return log.Code("read_only").Errorf("user %d may not change %s", args.Principal.UserID, x.Name())
	}
	md := strings.TrimSpace(prosemirror.Markdown(node))
	published := ""
	if doc, ok := Published(lesson); ok {
		published = strings.TrimSpace(prosemirror.Markdown(doc))
	}
	by := ""
	if args.Principal.Kind == features.PrincipalUser {
		by = strconv.FormatUint(args.Principal.UserID, 10)
	}
	space := str(lesson["lessonSpace"])
	if space == "" {
		space = str(channel["space"])
	}
	a, _ := json.Marshal(map[string]any{"content": env.Doc, "text": md, "by": by, "changed": md != published,
		"channel": str(lesson["channel"]), "space": space, "author": str(lesson["author"]), "owner": str(channel["owner"])})
	app := features.ServiceArgs{Ctx: args.Context(), Principal: features.AppPrincipal(x.tenant, appID), Meta: args.Meta}
	res := x.deps.Records.Bus.Execute(bus.Request{ServiceArgs: app, ID: "nexuslesson-" + strconv.FormatUint(features.NewTSID(), 10), Type: "nexus.lessonDraft.save", Target: x.id, Args: a})
	if len(res.Problems) > 0 {
		return log.Code("save_refused").Errorf("%s", res.Problems[0].Message)
	}
	if res.Common.Code >= 300 {
		return log.Code(res.Common.ErrorCode).Errorf("%s", res.Common.Message)
	}
	return nil
}

// Published is a lesson's published article as a document: its body, else
// its Markdown made into one (a lesson whose text is only its title has
// none).
func Published(lesson data.Record) (prosemirror.Node, bool) {
	if hasDoc(lesson["body"]) {
		var n prosemirror.Node
		if json.Unmarshal(lesson["body"], &n) == nil && n.Type == "doc" {
			return n, true
		}
	}
	text := strings.TrimSpace(str(lesson["text"]))
	if text == "" || text == strings.TrimSpace(str(lesson["subject"])) {
		return prosemirror.Node{}, false
	}
	return prosemirror.FromMarkdown(text), true
}

// MayEditLesson tells whether args' principal writes a lesson's article:
// its author, its channel's owner, its space's moderators, the Nexus
// administrators and the tenant's Owner and Administrators, as
// nexus.lesson.update decides. Guests only as a space's moderator.
func MayEditLesson(args features.ServiceArgs, lesson, channel data.Record) bool {
	p := args.Principal
	ctx := args.Context()
	if p.Kind == features.PrincipalApp || p.Kind == features.PrincipalService {
		return true
	}
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return false
	}
	me := strconv.FormatUint(p.UserID, 10)
	if str(lesson["author"]) == me || str(channel["owner"]) == me {
		return true
	}
	space := str(lesson["lessonSpace"])
	if space == "" {
		space = str(channel["space"])
	}
	if space != "" && authz.May(ctx, p, "space.manageLessons", space) {
		return true
	}
	if p.Guest {
		return false
	}
	return authz.HasRoleOf(ctx, p, "nexus", "admin", "tenant") || authz.IsOwner(ctx, p) || authz.HoldsRole(ctx, p, "5") || authz.HoldsRole(ctx, p, "6")
}

func hasDoc(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

func truthy(raw json.RawMessage) bool {
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}
