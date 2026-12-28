package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
)

// guestDoc lets everybody in, and says whether guests may be.
type guestDoc struct {
	key    string
	guests bool
}

func (d guestDoc) Key() string                                                 { return d.key }
func (d guestDoc) Name() string                                                { return d.key }
func (guestDoc) Load(features.ServiceArgs) (string, error)                     { return "", nil }
func (guestDoc) Save(features.ServiceArgs, string) error                       { return nil }
func (guestDoc) Access(features.ServiceArgs) (bool, *features.ServiceResponse) { return false, nil }
func (d guestDoc) Guests() bool                                                { return d.guests }

// TestGuestsInRooms (forge 83d-1): a guest opens and joins only a document
// that says it is open to guests, however it is reached.
func TestGuestsInRooms(t *testing.T) {
	s := newService(WithGracePeriod(time.Hour), WithDocumentKinds(func(string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(_ features.ServiceArgs, ref json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return guestDoc{key: string(ref), guests: string(ref) == `"open"`}, nil
		}}, true
	}))
	who := func(guest bool) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: 1, Guest: guest}}
	}
	open := func(guest bool, ref string) collabservice.OpenFileResponse {
		return s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: who(guest), Kind: "x", Ref: json.RawMessage(ref)})
	}
	if r := open(true, `"closed"`); r.Common.Code != http.StatusForbidden || r.Common.ErrorCode != "not_for_guests" {
		t.Fatalf("a guest opened a closed document: %+v", r.Common)
	}
	closed := open(false, `"closed"`)
	if closed.Common.Code != 200 {
		t.Fatal(closed.Common)
	}
	// the room is there now, and its id known
	if r := s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: who(true), FileID: closed.FileID, Conn: newFakeConn()}); r.Common.ErrorCode != "not_for_guests" {
		t.Fatalf("a guest joined a closed room: %+v", r.Common)
	}
	r := open(true, `"open"`)
	if r.Common.Code != 200 {
		t.Fatalf("a guest is kept out of an open document: %+v", r.Common)
	}
	c := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: who(true), FileID: r.FileID, Conn: c})
	c.expectControl(t, "the writer's role", func(c control) bool { return c.Op == "role" && c.Writer })
}
