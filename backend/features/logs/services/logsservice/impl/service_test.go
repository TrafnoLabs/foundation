package impl

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
)

// fakeVictoria answers the query endpoints and records what it was sent.
func fakeVictoria(t *testing.T) (*httptest.Server, *[]url.Values, *[]string) {
	t.Helper()
	var calls []url.Values
	var ingested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/insert/jsonline" {
			body, _ := io.ReadAll(r.Body)
			ingested = append(ingested, strings.Split(strings.TrimSpace(string(body)), "\n")...)
			return
		}
		_ = r.ParseForm()
		calls = append(calls, r.PostForm)
		switch r.URL.Path {
		case "/select/logsql/query":
			if strings.Contains(r.PostForm.Get("query"), "sortt") {
				http.Error(w, "cannot parse `query` arg [level:error | sortt]: unexpected pipe name \"sortt\"; context: [level:error | sortt]", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"_time":"2026-10-23T08:00:00Z","_msg":"older"}`+"\n"+`{"_time":"2026-10-23T09:00:00Z","_msg":"newer"}`+"\n"+`{"_time":"2026-10-23T07:00:00Z","_msg":"oldest"}`+"\n")
		case "/select/logsql/stats_query_range":
			_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"__name__":"errors","app":"mail"},"values":[[1766400000,"3"],[1766400060,"NaN"],[1766400120,"4.5"]]},{"metric":{"__name__":"who","app":"mail"},"values":[[1766400000,"[\"a\"]"]]}]}}`)
		case "/select/logsql/field_values":
			_, _ = io.WriteString(w, `{"values":[{"value":"error","hits":3}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &ingested
}

func newTestService(t *testing.T, target string) (*service, *logging.Victoria) {
	t.Helper()
	v := logging.NewVictoria(logging.VictoriaOptions{App: "foundation", Instance: "test", FlushEvery: 10 * time.Millisecond, Errors: io.Discard})
	t.Cleanup(func() { v.Close(context.Background()) })
	v.SetTarget(logging.Target{URL: target})
	return newService(WithVictoria(v)), v
}

func args() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
}

func TestQuerySortsAndLimits(t *testing.T) {
	srv, calls, _ := fakeVictoria(t)
	s, _ := newTestService(t, srv.URL)

	resp := s.Query(logsservice.QueryArgs{ServiceArgs: args(), Query: "level:error", Limit: 2})
	if resp.Common.Code != http.StatusOK {
		t.Fatalf("status %d: %s", resp.Common.Code, resp.Common.Message)
	}
	if len(resp.Rows) != 2 || resp.Rows[0]["_msg"] != "newer" || resp.Rows[1]["_msg"] != "older" || !resp.Limited {
		t.Errorf("rows %v limited %v; want newer, older and limited", resp.Rows, resp.Limited)
	}
	sent := (*calls)[0]
	if sent.Get("limit") != "3" || sent.Get("query") != "level:error" || sent.Get("start") == "" || sent.Get("end") == "" {
		t.Errorf("sent %v", sent)
	}
	// allow-all authz may read every tenant's logs, so nothing is scoped yet
	if sent.Has("extra_filters") {
		t.Errorf("scoped to %q", sent.Get("extra_filters"))
	}
}

func TestQueryParseError(t *testing.T) {
	srv, _, _ := fakeVictoria(t)
	s, _ := newTestService(t, srv.URL)

	resp := s.Query(logsservice.QueryArgs{ServiceArgs: args(), Query: "level:error | sortt"})
	if resp.Common.Code != http.StatusBadRequest || resp.Common.ErrorCode != "bad_query" {
		t.Fatalf("got %d %q", resp.Common.Code, resp.Common.ErrorCode)
	}
	if qe := resp.QueryError; qe == nil || qe.Offset != len("level:error | sortt") || qe.Message != `unexpected pipe name "sortt"` {
		t.Errorf("query error %+v", resp.QueryError)
	}
}

func TestStatsRange(t *testing.T) {
	srv, calls, _ := fakeVictoria(t)
	s, _ := newTestService(t, srv.URL)
	at := time.Unix(1766400000, 0)
	hour := logsservice.Range{Start: at, End: at.Add(time.Hour)}

	resp := s.StatsRange(logsservice.StatsRangeArgs{ServiceArgs: args(), Range: hour, Query: "level:error | stats by (app) count() errors", Step: time.Minute})
	if resp.Common.Code != http.StatusOK || len(resp.Series) != 1 { // what is no number is no line
		t.Fatalf("%d, %+v", resp.Common.Code, resp.Series)
	}
	one := resp.Series[0]
	if one.Name != "errors" || len(one.Fields) != 1 || one.Fields["app"] != "mail" || len(one.Points) != 60 || one.Points[2] != [2]float64{1766400120, 4.5} || one.Points[59] != [2]float64{1766403540, 0} {
		t.Errorf("series %+v", one)
	}
	if got := (*calls)[0].Get("step"); got != "60s" {
		t.Errorf("step %q", got)
	}
	if resp := s.StatsRange(logsservice.StatsRangeArgs{ServiceArgs: args(), Range: hour, Query: "* | stats count() x", Step: time.Second}); resp.Common.ErrorCode != "bad_step" {
		t.Errorf("3600 points: %d %q", resp.Common.Code, resp.Common.ErrorCode)
	}
}

func TestCounts(t *testing.T) {
	for query, want := range map[string]bool{
		"level:error | stats by (app) count() errors":      true,
		"* | stats count() a, count_uniq(user.id) b":       true,
		"* | stats by (_msg) count() if (level:error) bad": false, // drawn with its gaps, which is only less pretty
		"* | stats avg(ms) ms":                             false,
		"* | stats count() a, max(ms) b":                   false,
		"count()":                                          false,
	} {
		if got := counts(query); got != want {
			t.Errorf("%s: %v", query, got)
		}
	}
}

func TestNotConfigured(t *testing.T) {
	s, _ := newTestService(t, "")
	resp := s.FieldValues(logsservice.FieldValuesArgs{ServiceArgs: args(), Field: "level"})
	if resp.Common.Code != http.StatusServiceUnavailable || resp.Common.ErrorCode != "logs_not_configured" {
		t.Errorf("got %d %q", resp.Common.Code, resp.Common.ErrorCode)
	}
	if got := s.Ingest(logsservice.IngestArgs{ServiceArgs: args(), Records: []logsservice.BrowserRecord{{Level: "error"}}}); got.Accepted != 0 {
		t.Errorf("accepted %d without storage", got.Accepted)
	}
}

func TestRangeLimits(t *testing.T) {
	srv, _, _ := fakeVictoria(t)
	s, _ := newTestService(t, srv.URL)
	end := time.Now()
	resp := s.Query(logsservice.QueryArgs{ServiceArgs: args(), Range: logsservice.Range{Start: end.Add(-40 * 24 * time.Hour), End: end}})
	if resp.Common.ErrorCode != "range_too_long" {
		t.Errorf("got %q", resp.Common.ErrorCode)
	}
}

func TestIngestUsesThePrincipal(t *testing.T) {
	srv, _, ingested := fakeVictoria(t)
	s, v := newTestService(t, srv.URL)

	resp := s.Ingest(logsservice.IngestArgs{ServiceArgs: args(), Records: []logsservice.BrowserRecord{
		{Level: "info", Message: "below warn"},
		{Level: "error", Message: "click failed", Domain: "kb", Trace: "tr1", Attrs: map[string]any{"user.id": "spoofed", "volumeId": "42"},
			Error: &logsservice.BrowserError{Name: "ServiceError", Message: "Not Found", Cause: &logsservice.BrowserError{Message: "inner"}}},
	}})
	if resp.Accepted != 1 {
		t.Fatalf("accepted %d, want 1", resp.Accepted)
	}
	v.Close(context.Background())
	if len(*ingested) != 1 {
		t.Fatalf("stored %d lines", len(*ingested))
	}
	var line map[string]any
	if err := json.Unmarshal([]byte((*ingested)[0]), &line); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"_msg": "click failed", "level": "error", "source": "browser", "app": "foundation", "instance": "test",
		"tenant.id": "1", "user.id": "1", "trace": "tr1", "domain": "kb", "attr.volumeId": "42", "attr.user.id": "spoofed",
		"error": "ServiceError: Not Found", "error.cause": "inner"}
	for k, val := range want {
		if line[k] != val {
			t.Errorf("%s = %v, want %v", k, line[k], val)
		}
	}
}

// What went wrong while somebody made a tenant of their own is not in the log
// of the business their browser was in (forge 79e-1).
func TestIngestLeavesOutWhoseTenant(t *testing.T) {
	srv, _, ingested := fakeVictoria(t)
	s, v := newTestService(t, srv.URL)
	s.Ingest(logsservice.IngestArgs{ServiceArgs: args(), Records: []logsservice.BrowserRecord{{Level: "error", Message: "← 409 POST /identity/tenants/make-personal", Domain: "http"}}})
	v.Close(context.Background())
	if len(*ingested) != 1 || strings.Contains((*ingested)[0], "tenant.id") {
		t.Errorf("stored %v", *ingested)
	}
}
