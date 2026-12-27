// Package nexus is the Nexus library app (forge 26d-3, iteration 26
// question 9): native channels' entity types, roles and row rules, command
// and query graphs, the unread projector, the triggers that keep private
// channels' grants and notify mentions, and the tools agents use, kept as
// the files under app/ (laid out as a Forge sample: app.json, entities/,
// graphs/). Seed imports and installs it in a tenant; Forge's starter
// seeds it with the other library apps (Files), and Forge's Messaging app
// requires it.
package nexus

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
)

var log = logging.In("nexus")

// AppID is the library app's id.
const AppID = "nexus"

// The entity types.
const (
	EntityChannel   = "nexusChannel"
	EntityMember    = "nexusMember"
	EntityMessage   = "nexusMessage"
	EntityReaction  = "nexusReaction"
	EntityAgent     = "nexusAgent"     // forge 28m: agents as channel members
	EntityApproval  = "nexusApproval"  // forge 26j-2: a member's answer to a proposed reply
	EntityIdentity  = "nexusIdentity"  // forge 26j-3a: an outside chat account linked to a person
	EntityPin       = "nexusPin"       // forge 26d-4: a message pinned to its channel
	EntityLinkClaim = "nexusLinkClaim" // forge 26j-3a: a person opening a one-time link
	EntityBotRun    = "nexusBotRun"    // forge 26j-3b: a bot mention's plan, waiting for its confirmation

	EntitySpace         = "nexusSpace"         // forge 26k-1: channels gathered for a team, a class or a community
	EntitySpaceMember   = "nexusSpaceMember"   // forge 26k-1: one membership of a space, <space>-<user>
	EntitySpaceTemplate = "nexusSpaceTemplate" // forge 26k-1: a tenant's own channels for new spaces
	EntityDocSeen       = "nexusDocSeen"       // forge 68r-1: which version of a space's or channel's document a person has seen
	EntityPostVersion   = "nexusPostVersion"   // forge 26k-2: a post as it was before an edit
	EntityBoard         = "nexusBoard"         // forge 26k-3a: a board of a forum channel
	EntityTopicMark     = "nexusTopicMark"     // forge 26k-3a: a moderator's or author's mark on a forum topic
	EntityTopicRead     = "nexusTopicRead"     // forge 26k-3b: how far one person has read a forum topic or board
	EntityWatch         = "nexusWatch"         // forge 26k-3b: one person watching a forum, board or topic
	EntityModAction     = "nexusModAction"     // forge 26k-3c: a moderator's action on a forum topic, applied by nexus.mod.apply
	EntityReport        = "nexusReport"        // forge 26k-3c-2: a member's report of a forum post to its moderators
	EntityInvite        = "nexusInvite"        // forge 68c-1: an invitation into a space, personal or open
	EntityBlock         = "nexusBlock"         // forge 68c-1: an email address blocked in the tenant
	EntityCommunity     = "nexusCommunity"     // forge 68j-1: a named group of spaces, its cohorts
	EntityBadge         = "nexusBadge"         // forge 68j-2: a label of a space or community
	EntityBadgeHolder   = "nexusBadgeHolder"   // forge 68j-2: a person holding a badge
	EntityUserBlock     = "nexusUserBlock"     // forge 68k-1: one person blocking another in the tenant
	EntityDmAsk         = "nexusDmAsk"         // forge 68k-1: a direct conversation asked for in a space
	EntityGroupAsk      = "nexusGroupAsk"      // forge 26m-3: what a conversation of several people was asked to do
	EntityLessonSection = "nexusLessonSection" // forge 170j-2: a section of a lessons channel
	EntityLessonDone    = "nexusLessonDone"    // forge 170j-2: one reader's mark that they finished a lesson
	EntityLessonDraft   = "nexusLessonDraft"   // forge 170j-7: a lesson's working copy, written together by its leads
	EntityPostDraft     = "nexusPostDraft"     // forge 68z-3: a post being written, or changes to a published one
	EntityCardOut       = "nexusCardOut"       // forge 66c-4: what a record card says on an outside chat service
	EntityCardPress     = "nexusCardPress"     // forge 66c-4: a linked person's press of such a card's button
	EntityFeedback      = "nexusFeedback"      // forge 68n-1: a message and the piece of work it became
	EntityFeedbackBoard = "nexusFeedbackBoard" // forge 68n-1: the Tasks project a space's feedback goes to
	EntityTriage        = "nexusTriage"        // forge 68n-3: what a space's triage agent proposes for a message
	EntityFeedbackItem  = "nexusFeedbackItem"  // forge 68n-1: a task on a space's feedback board, as its moderators see it
)

//go:embed app
var files embed.FS

// Files are the app's files (app.json, entities/, graphs/), as Forge's
// starter loads a library app.
func Files() fs.FS {
	sub, _ := fs.Sub(files, "app")
	return sub
}

// Document is the app as an export document, which Seed imports.
func Document() (apps.Document, error) {
	d := apps.Document{Format: apps.DocumentFormat, App: AppID, Version: 1, ExportedAt: time.Now().UTC()}
	fsys := Files()
	raw, err := fs.ReadFile(fsys, "app.json")
	if err != nil {
		return d, log.Wrap(err)
	}
	if err := json.Unmarshal(raw, &d.Manifest); err != nil {
		return d, log.Wrapf(err, "app.json")
	}
	names, _ := fs.Glob(fsys, "entities/*.json")
	sort.Strings(names)
	for _, n := range names {
		raw, err := fs.ReadFile(fsys, n)
		if err != nil {
			return d, log.Wrap(err)
		}
		var e records.EntityType
		if err := json.Unmarshal(raw, &e); err != nil {
			return d, log.Wrapf(err, "%s", n)
		}
		e.ID = strings.TrimSuffix(strings.TrimPrefix(n, "entities/"), ".json")
		e.Version = 1
		d.Parts.Entities = append(d.Parts.Entities, apps.EntityPart{ID: e.ID, Version: 1, Entity: e})
	}
	nodes := map[string]bool{}
	names, _ = fs.Glob(fsys, "graphs/*.json")
	sort.Strings(names)
	for _, n := range names {
		raw, err := fs.ReadFile(fsys, n)
		if err != nil {
			return d, log.Wrap(err)
		}
		var g cognition.Graph
		if err := json.Unmarshal(raw, &g); err != nil {
			return d, log.Wrapf(err, "%s", n)
		}
		g.Version = 1
		d.Parts.Graphs = append(d.Parts.Graphs, apps.GraphPart{ID: g.ID, Version: 1, Graph: g})
		for _, n := range g.Nodes {
			nodes[n.Type] = true
		}
	}
	d.Primitives.Components = []string{}
	d.Primitives.Graphs = []string{}
	d.Primitives.Nodes = slices.Sorted(maps.Keys(nodes))
	return d, nil
}

// Seed imports the app into args' tenant and installs it, once, as the
// tenant's service principal: an installed app is left alone, and an
// imported one is only installed.
func Seed(args features.ServiceArgs, store live.Store, svc appservice.Service, b *bus.Bus) error {
	args = features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipal(args.Principal.TenantID), Meta: args.Meta}
	tenant := args.Principal.TenantID
	ctx := args.Context()
	if p, ok := store.(interface {
		Settle(context.Context, uint64, string) error
	}); ok {
		_ = p.Settle(ctx, tenant, installs.Projector)
	}
	if _, ok := installs.Get(ctx, store, tenant, AppID); ok {
		return nil
	}
	if _, ok := manifests.GetVersion(args, store, AppID, 1); !ok {
		d, err := Document()
		if err != nil {
			return err
		}
		resp := svc.Import(appservice.ImportArgs{ServiceArgs: args, Document: d})
		if resp.Common.Code >= 300 && resp.Common.ErrorCode != "app_import_exists" {
			raw, _ := json.Marshal(resp)
			s := string(raw)
			if len(s) > 1500 {
				s = s[:1500]
			}
			return log.Code("seed_failed").Errorf("cannot import the nexus app: %s %s", resp.Common.Message, s)
		}
	}
	raw, _ := json.Marshal(map[string]any{"version": 1})
	res := b.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("nexus-install-%d", tenant), Type: "app.install", Target: AppID, Args: raw})
	if res.Common.Code >= 300 {
		return log.Code("seed_failed").Errorf("cannot install the nexus app: %s", res.Common.Message)
	}
	return nil
}
