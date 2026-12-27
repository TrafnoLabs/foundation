package nexus_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Forge 81n-1: an EPUB in a message is read where it is, by whoever may
// open the message's files and by nobody else, at any of its addresses.
func TestReadBook(t *testing.T) {
	const gus, zed = 60, 62 // a guest of the space, and one of no space
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, _, u uint64) (bool, error) { return u >= 60, nil })
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	f := s.fileServer(nexusfiles.Settings{}, time.Now)
	data.GuardFiles("nexus", nexusfiles.Guard{Deps: func() nexusfiles.Deps { return f.d }})
	t.Cleanup(func() { data.GuardFiles("nexus", nil) })
	s.ok(ana, "space.create", "sp", map[string]any{"name": "Readers", "private": true})
	s.ok(ana, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(gus), "role": "writer"})
	until(t, "in general", func() bool { return s.get(ana, "nexusMember", fmt.Sprint("sp-general-", gus)) != nil })

	who := func(r *http.Request) (features.Principal, error) {
		var u uint64
		if _, err := fmt.Sscan(r.Header.Get("X-User"), &u); err != nil {
			return features.Principal{}, errors.New("no session")
		}
		return features.Principal{Kind: features.PrincipalUser, UserID: u, TenantID: 1}, nil
	}
	r := gin.New()
	r.Use(rest.Middleware(rest.WithAuthenticate(func(r *http.Request) (features.Principal, error) {
		if p, err := who(r); err == nil {
			return p, nil
		}
		return features.AnonymousPrincipal(), nil
	})))
	nexusfiles.RegisterReader(r, func() nexusfiles.Deps { return f.d }, nexusfiles.Sessions{Guest: who,
		Member: func(args features.ServiceArgs, _ string) (features.ServiceArgs, *features.ServiceResponse) {
			return args, nil
		}}, reader.New(func() reader.Deps {
		return reader.Deps{Read: epub.InProcess, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.srv.JS(), nil }}
	}))
	get := func(as uint64, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if as != 0 {
			req.Header.Set("X-User", fmt.Sprint(as))
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	doc := prosemirror.Node{Type: "doc", Content: []prosemirror.Node{{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: "The tide was out."}}}}}
	raw, err := epub.Write(epub.Book{Title: "The Tally", Chapters: []epub.Chapter{{Title: "One", Doc: doc}}})
	if err != nil {
		t.Fatal(err)
	}
	book := f.must(ana, "sp-general", "tally.epub", string(raw.Bytes))
	if book.ContentType != "application/epub+zip" {
		t.Errorf("it is kept as %s", book.ContentType)
	}
	note := f.must(ana, "sp-general", "a.txt", "The tide in a note")
	s.ok(ana, "message.post", "m1", map[string]any{"channel": "sp-general", "text": "read this", "files": []any{book, note}})
	s.settle()

	guest, member := nexusfiles.GuestReadPath+"1/m1/"+book.ID, nexusfiles.MemberReadPath+"1/m1/"+book.ID
	for as, base := range map[uint64]string{gus: guest, ana: member} {
		if w := get(as, base+"/p/0"); w.Code != 200 || !strings.Contains(w.Body.String(), "The tide was out.") || !strings.Contains(w.Body.String(), `data-base="`+base+`"`) {
			t.Errorf("%d reads: %d %s", as, w.Code, w.Body)
		}
	}
	for _, path := range []string{"", "/p/0", "/contents", "/about", "/search?q=tide", "/book.css"} {
		for _, x := range []struct {
			as   uint64
			base string
			code int
		}{{0, guest, 401}, {0, member, 401}, {zed, guest, 404}, {cy, member, 404}, {ana, nexusfiles.MemberReadPath + "7/m1/" + book.ID, 404}, {ana, nexusfiles.MemberReadPath + "1/m2/" + book.ID, 404}, {ana, nexusfiles.MemberReadPath + "1/m1/" + note.ID, 404}} {
			if w := get(x.as, x.base+path); w.Code != x.code || strings.Contains(w.Body.String(), "The tide") || strings.Contains(w.Body.String(), "Tally") {
				t.Errorf("%d reads %s: %d, want %d", x.as, x.base+path, w.Code, x.code)
			}
		}
	}
	s.ok(ana, "message.delete", "m1", nil)
	s.settle()
	if w := get(gus, guest+"/p/0"); w.Code != 404 {
		t.Errorf("after the message is deleted: %d", w.Code)
	}
}
