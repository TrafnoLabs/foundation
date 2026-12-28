package docsapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/docs/drive"
	"github.com/SgtFlame/foundation/backend/features/docs/drive/drivetest"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// memSecrets keeps connections' secrets in memory.
type memSecrets struct{}

var secretValues sync.Map

func (memSecrets) Put(_ context.Context, ref config.SecretRef, value string) (map[string]any, error) {
	secretValues.Store(ref.Name(), value)
	return map[string]any{"$mem": ref.Name()}, nil
}
func (memSecrets) Get(_ context.Context, ref config.SecretRef, _ map[string]any) (string, error) {
	if v, ok := secretValues.Load(ref.Name()); ok {
		return v.(string), nil
	}
	return "", fmt.Errorf("no secret %s", ref.Name())
}
func (memSecrets) Delete(context.Context, config.SecretRef) error { return nil }
func (memSecrets) Hints() bool                                    { return false }

// storeParse reads Word documents from the file store, as the parse
// service does: only a file the caller uploaded.
type storeParse struct{ s *stack }

func (storeParse) ParsePDF(args parseservice.ParsePDFArgs) parseservice.ParsePDFResponse {
	return parseservice.ParsePDFResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (storeParse) DrawPDF(args parseservice.DrawPDFArgs) parseservice.DrawPDFResponse {
	return parseservice.DrawPDFResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (p storeParse) ParseCSV(args parseservice.ParseCSVArgs) parseservice.ParseCSVResponse {
	return parseservice.ParseCSVResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (p storeParse) ParseText(args parseservice.ParseTextArgs) parseservice.ParseTextResponse {
	return parseservice.ParseTextResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (p storeParse) ParseArchive(args parseservice.ParseArchiveArgs) parseservice.ParseArchiveResponse {
	return parseservice.ParseArchiveResponse{Common: *args.Fail(http.StatusNotImplemented, os.ErrInvalid)}
}

func (p storeParse) ParseDocx(args parseservice.ParseDocxArgs) parseservice.ParseDocxResponse {
	ctx, tenant := args.Context(), args.Principal.TenantID
	who, ok, err := p.s.files.Uploader(ctx, tenant, args.File)
	if err != nil || !ok || who != args.Principal.UserID {
		return parseservice.ParseDocxResponse{Common: *args.Fail(http.StatusNotFound, os.ErrNotExist)}
	}
	r, _, _, err := p.s.files.Open(ctx, tenant, args.File)
	if err != nil {
		return parseservice.ParseDocxResponse{Common: *args.Fail(http.StatusNotFound, err)}
	}
	raw, _ := io.ReadAll(r)
	r.Close()
	res, err := docx.InProcess(ctx, raw)
	if err != nil {
		return parseservice.ParseDocxResponse{Common: *args.Fail(http.StatusBadRequest, err)}
	}
	return parseservice.ParseDocxResponse{Common: features.OK(), File: res.File, Title: res.Title, Warnings: res.Warnings, Name: args.File}
}

// Google Docs import (35d-2), on the drive test server: listing pages
// through cursors; importing queues a job per document version, so asking
// twice imports once, and a rate-limited export is retried and still
// imports once; the page is the document as a Word import makes it, and
// its importer is notified.
func TestGoogleDocsImport(t *testing.T) {
	s := newStack(t)
	word, err := os.ReadFile("../../text/docx/testdata/docx/tracked.docx")
	if err != nil {
		t.Fatal(err)
	}
	d := drivetest.New("tok", "ana@example.test")
	d.PageSize = 1
	d.Add(
		drivetest.File{ID: "doc-a", Name: "Team handbook", MimeType: drive.GoogleDocType, Modified: "2026-11-20T09:00:00.000Z", Docx: word},
		drivetest.File{ID: "doc-b", Name: "Release checklist", MimeType: drive.GoogleDocType, Modified: "2026-11-19T09:00:00.000Z", Docx: word},
	)
	api := httptest.NewServer(d)
	defer api.Close()
	s.parse = storeParse{s}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := connections.Serve(ctx, s.nats.Conn(), s.connDeps); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = adapter.Serve(ctx, s.nats.Conn(), adapter.Options{Name: "drive-test", Types: []connectors.Type{drivetest.Type()}, Contracts: []connectors.Contract{drive.Contract()},
			Impls: []adapter.Impl{drivetest.Impl(api.URL+"/drive/v3", func() drive.Store { return s.files })}})
	}()
	res := s.try("connection.create", "", map[string]any{"type": drivetest.TypeID, "name": "Drive", "owner": "tenant", "settings": map[string]any{"accessToken": "tok"}})
	if res.Common.Code >= 300 {
		t.Fatalf("connection.create: %s %+v", res.Common.Message, res.Problems)
	}
	conn := res.Target
	until(t, "the drive online", func() bool {
		_, e := s.dispatcher.Call(s.args(), connectors.Call{Contract: drive.ContractRef, Operation: "check", Connection: conn, Args: json.RawMessage(`{}`)})
		return e == nil
	})

	// A page at a time
	out := s.call("fn-docs-listGoogleDocs", cognition.Values{"connection": conn})
	files, _ := out["files"].([]any)
	if len(files) != 1 || out["cursor"] == "" || !strings.Contains(fmt.Sprint(files), "Team handbook") {
		t.Fatalf("the first page: %v", out)
	}
	next := s.call("fn-docs-listGoogleDocs", cognition.Values{"connection": conn, "cursor": out["cursor"]})
	if !strings.Contains(fmt.Sprint(next["files"]), "Release checklist") || next["cursor"] != "" {
		t.Fatalf("the second page: %v", next)
	}

	// Import the handbook twice, its first export rate limited
	d.FailOnce("/drive/v3/files/doc-a/export", http.StatusTooManyRequests)
	s.runTriggers()
	for range 2 {
		if q := s.call("fn-docs-importGoogleDocs", cognition.Values{"connection": conn, "files": files, "volume": volumeID}); fmt.Sprint(q["queued"]) != "1" {
			t.Fatalf("queued: %v", q)
		}
	}
	until(t, "the imported page", func() bool { return slices.Contains(s.titles(""), "Team handbook") })
	until(t, "the importer told", func() bool { return slices.Contains(s.notified(owner), "Imported Team handbook from Google Docs") })
	time.Sleep(2 * time.Second) // a second import would have run by now
	n := 0
	for _, title := range s.titles("") {
		if title == "Team handbook" {
			n++
		}
	}
	if n != 1 || d.Exports != 1 {
		t.Fatalf("%d pages from %d exports, want one of each", n, d.Exports)
	}
}
