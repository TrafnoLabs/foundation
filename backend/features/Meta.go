package features

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// Meta says what a piece of work is for, so the usage it causes can be
// attributed (documentation/Usage.md). Callers set what they know and
// leave the rest empty.
type Meta struct {
	Feature        string // e.g. "chat", "embed-index", "embed-query"
	Level          string // the chat level, empty outside the chat levels
	ConversationID uint64
	RoundID        uint64
	FileID         uint64
	RunID          uint64 // the Cognition run, and NodeID the node in it, that made the call
	NodeID         string
	// Debug logs the work's AI calls in detail: a conversation's Debug
	// setting, for finding why a provider refuses a request.
	Debug bool
	// Private keeps the work's prompts and replies out of the usage captures
	// (forge 73b-2): it is part of a private graph's run, whose values an
	// administrator may not read.
	Private bool
	// Classes are the data classes the work has read (forge 64f-2), which
	// the model policy checks each model call against. A call made in a
	// run adds what the run's dataclass.Holder holds when it is sent.
	Classes dataclass.Set
	// Fallback names the model the policy replaced on this call, and why:
	// "<model> (<class>)"; empty when the call went where it was asked.
	Fallback string
	// Workspace is the workspace the work was asked for in (forge 16e),
	// whose switched off Chronicle entries no model is given
	// (chronicle.ActiveOnly). Only the server sets it, for the person who
	// asked; work that nobody asked for in one has none.
	Workspace WorkspaceRef
}

// DefaultWorkspace is the id of every person's Default workspace.
const DefaultWorkspace = "default"

// WorkspaceRef names one person's workspace; the zero one is none.
type WorkspaceRef struct {
	UserID uint64 `json:"userId,string,omitempty"`
	ID     string `json:"id,omitempty"`
}

// String is the workspace as one text, "<user>/<id>"; empty for none. A
// record keeps it so (forge 16e-4: an assignment's, for its later turns).
func (w WorkspaceRef) String() string {
	if w.ID == "" {
		return ""
	}
	return strconv.FormatUint(w.UserID, 10) + "/" + w.ID
}

// ParseWorkspace reads what String wrote; empty text is no workspace.
func ParseWorkspace(s string) (WorkspaceRef, error) {
	if s == "" {
		return WorkspaceRef{}, nil
	}
	user, id, ok := strings.Cut(s, "/")
	n, err := strconv.ParseUint(user, 10, 64)
	if !ok || err != nil || n == 0 || id == "" {
		return WorkspaceRef{}, fmt.Errorf("%q names no workspace", s)
	}
	return WorkspaceRef{UserID: n, ID: id}, nil
}

// WithFeature is m with Feature set, unless it already has one.
func (m Meta) WithFeature(feature string) Meta {
	if m.Feature == "" {
		m.Feature = feature
	}
	return m
}

type callKey struct{}

type call struct {
	principal Principal
	meta      Meta
}

// CallFrom is the principal and Meta that ServiceArgs.CallContext stored in
// ctx; ok is false when there are none.
func CallFrom(ctx context.Context) (p Principal, m Meta, ok bool) {
	c, ok := ctx.Value(callKey{}).(call)
	return c.principal, c.meta, ok
}
