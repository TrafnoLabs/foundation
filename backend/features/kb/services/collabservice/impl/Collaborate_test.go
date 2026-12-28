package impl

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
)

// lentDoc is a document whose people change while it is open.
type lentDoc struct {
	memDoc
	may atomic.Int32 // 0 change, 1 read, 2 nothing, 3 it cannot be told
}

func (l *lentDoc) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	if args.Principal.UserID == 1 {
		return false, nil
	}
	switch l.may.Load() {
	case 0:
		return false, nil
	case 1:
		return true, nil
	case 2:
		return false, args.Fail(http.StatusForbidden, log.Code("forbidden").New("not shared with you"))
	}
	return false, args.Fail(http.StatusInternalServerError, log.New("no answer"))
}

// Somebody a document is shared with no more leaves its room without
// anything of theirs asking (forge 83c-1), and one who may do less than when
// they came opens it again.
func TestRoomLooksAgain(t *testing.T) {
	was := lookAgain
	lookAgain = 20 * time.Millisecond
	t.Cleanup(func() { lookAgain = was })
	doc := &lentDoc{memDoc: memDoc{text: "Ours"}}
	kinds := func(kind string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(features.ServiceArgs, json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return doc, nil
		}}, kind == "mem"
	}
	s := newService(WithGracePeriod(time.Hour), WithDocumentKinds(kinds))
	join := func(user uint64) chan collabservice.CollaborateResponse {
		as := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
		opened := s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: as, Kind: "mem", Ref: json.RawMessage(`{}`)})
		if opened.Common.Code != 200 {
			t.Fatalf("OpenDoc = %+v", opened.Common)
		}
		conn, left := newFakeConn(), make(chan collabservice.CollaborateResponse, 1)
		go func() {
			left <- s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as, FileID: opened.FileID, Conn: conn})
		}()
		conn.expectControl(t, "a role", func(c control) bool { return c.Op == "role" })
		return left
	}
	stays := func(what string, left chan collabservice.CollaborateResponse) {
		t.Helper()
		select {
		case resp := <-left:
			t.Fatalf("%s: left with %+v", what, resp.Common)
		case <-time.After(150 * time.Millisecond):
		}
	}
	leaves := func(what string, left chan collabservice.CollaborateResponse, code uint16) {
		t.Helper()
		select {
		case resp := <-left:
			if resp.Common.Code != code {
				t.Fatalf("%s: left with %+v", what, resp.Common)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: still there", what)
		}
	}

	ana, bo := join(1), join(2)
	stays("nothing changed", bo)
	doc.may.Store(3)
	stays("it could not be told", bo)
	doc.may.Store(1)
	leaves("only to read now", bo, http.StatusNotFound)
	bo = join(2)
	stays("a reader", bo)
	doc.may.Store(2)
	leaves("not shared any more", bo, http.StatusForbidden)
	stays("the one it is still shared with", ana)
}
