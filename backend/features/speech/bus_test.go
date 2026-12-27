package speech_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/speech"
	"github.com/SgtFlame/foundation/backend/features/speech/speechtest"
	"github.com/SgtFlame/foundation/backend/features/text/ssml"
)

type charge struct {
	provider, op, feature string
	cost                  int64
}

// A segment goes over the bus to the test server on the default
// connection and is metered by its characters under the speech feature;
// the same key again is answered by the ledger, reaching the server and
// the meter once; with no connection speech is refused.
func TestSynthesizeOverTheBus(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(connectors.Contracts, connectors.Types, cognition.Nodes)
	speech.Contribute(reg)
	speechtest.Contribute(reg)
	var d speech.Deps
	speech.ContributeNodes(reg, func() speech.Deps { return d })

	srv := natsd.StartTest(t)
	files := recordsfiles.New(srv.JS())
	r := connectors.NewRegistry(reg, srv.JS())
	t.Cleanup(r.Close)
	types := connectors.ConnectionsFunc(func(_ features.ServiceArgs, c string) (string, error) {
		if c != "c1" {
			return "", errors.New("no such connection")
		}
		return speechtest.TypeID, nil
	})
	var mu sync.Mutex
	var charges []charge
	conn := "c1"
	d = speech.Deps{
		Connectors: connectors.Deps{Registry: r, Dispatcher: &connectors.Dispatcher{NC: srv.Conn(), Registry: r, Connections: types, Timeout: 10 * time.Second}},
		Meter: func(ctx context.Context, provider, op string, status int, start time.Time, cost int64, currency string) {
			mu.Lock()
			defer mu.Unlock()
			_, m, _ := features.CallFrom(ctx)
			charges = append(charges, charge{provider, op, m.Feature, cost})
		},
		Default: func(features.ServiceArgs) string { return conn },
	}
	s := speechtest.New()
	o := s.Options("speech", func() recordsfiles.Files { return files })
	o.Resolve = func(_ context.Context, tenant uint64, typ, connection string) (adapter.Connection, error) {
		return adapter.Connection{ID: connection, Type: typ, Tenant: tenant, Settings: json.RawMessage(`{}`)}, nil
	}
	nc, err := srv.Connect("adapter")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = adapter.Serve(ctx, nc, o); close(done) }()
	t.Cleanup(func() { cancel(); <-done; nc.Close() })

	sa := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 1}}
	a := speech.SynthesizeArgs{Segment: ssml.FromText("Press New lesson.").Segments[0], Voice: "test-ada", Key: "guide-1-s1"}
	var res speech.Synthesized
	var e *connectors.Error
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, e = speech.Synthesize(sa, d, "", a)
		if e == nil || time.Now().After(deadline) || e.Code != connectors.CodeUnavailable {
			break
		}
		time.Sleep(100 * time.Millisecond) // until the adapter is online
	}
	if e != nil || res.File.ID == "" || res.Characters != 17 || res.Provider != speechtest.TypeID {
		t.Fatalf("%+v %v", res, e)
	}
	again, e := speech.Synthesize(sa, d, "", a)
	if e != nil || again.File.ID != res.File.ID {
		t.Fatalf("a retry spoke again: %+v %v", again, e)
	}
	if n := len(s.Calls(1, "c1")); n != 1 {
		t.Fatalf("%d calls reached the server", n)
	}
	if len(charges) != 1 || charges[0] != (charge{speechtest.TypeID, "synthesize", speech.Feature, 17 * speechtest.MicrosPerChar}) {
		t.Fatalf("%+v", charges)
	}
	vs, e := speech.ListVoices(sa, d, "", "en")
	if e != nil || len(vs.Voices) != 2 {
		t.Fatalf("%+v %v", vs, e)
	}
	conn = ""
	closed := sa // what was read in this work is closed to AI (forge 81c-1)
	closed.Ctx, _ = dataclass.With(sa.Context())
	dataclass.Note(closed.Ctx, dataclass.Closed)
	if _, e := speech.Synthesize(closed, d, "", a); e == nil || e.Code != connectors.CodeRefused {
		t.Errorf("words closed to AI were spoken: %v", e)
	}
	if _, e := speech.Synthesize(sa, d, "", a); e == nil || e.Code != connectors.CodeRefused {
		t.Fatalf("with no connection: %v", e)
	}
}
