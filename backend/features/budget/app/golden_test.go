package budgetapp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	budgetapp "github.com/SgtFlame/foundation/backend/features/budget/app"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/sheets"
)

// said is all that was logged during a test, at every level.
type said struct {
	sync.Mutex
	bytes.Buffer
}

func (s *said) Write(b []byte) (int, error) {
	s.Lock()
	defer s.Unlock()
	return s.Buffer.Write(b)
}

// The made-up year of budget/testdata/year, typed into the app: its pages'
// and its spreadsheet's figures are those worked out apart from this code,
// and nobody else, the tenant's Owner among them, finds any of it anywhere.
func TestGoldenYearInTheApp(t *testing.T) {
	var logged said
	was := slog.Default()
	if err := logging.Setup(&logged, "json", slog.LevelDebug); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slog.SetDefault(was) })

	var y struct{ Plan o }
	var figures struct {
		Months []struct {
			Month, In, Out, Saved, Left, Closing string
			Lines                                map[string]string
		}
		Paydays []struct{ ID, Day, Amount, Usual string }
		Costs   map[string]string
		Closing string
	}
	for name, to := range map[string]any{"year.json": &y, "figures.json": &figures} {
		b, err := os.ReadFile("../testdata/year/" + name)
		if err == nil {
			err = json.Unmarshal(b, to)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	s := newStack(t)
	s.runTriggers()

	// Typed as its person types it; the marked words are looked for below
	const mark = "HERONWOOD"
	ids := map[string]string{}
	rows := func(what string) (out []o) {
		for _, x := range y.Plan[what].([]any) {
			out = append(out, maps.Clone(x.(o)))
		}
		return out
	}
	only := func(x o, more o, drop ...string) o {
		for _, k := range append(drop, "id") {
			delete(x, k)
		}
		maps.Copy(x, more)
		return x
	}
	plan := s.as(ana, "plan.set", id(), o{"name": mark + " budget", "zone": "America/Chicago", "opening": y.Plan["opening"], "openingDay": y.Plan["openingDay"]})
	for _, x := range rows("incomes") {
		key, name := x["id"].(string), mark+" "+x["name"].(string)
		ids[key] = s.as(ana, "income.set", id(), only(x, o{"plan": plan, "name": name}))
	}
	for _, x := range rows("lines") {
		key, name := x["id"].(string), mark+" "+x["name"].(string)
		ids[key] = s.as(ana, "line.set", id(), only(x, o{"plan": plan, "name": name}, "category"))
	}
	var off, typed []o
	for _, x := range rows("daysOff") {
		off = append(off, only(x, o{"name": mark + " " + x["name"].(string)}))
	}
	s.as(ana, "dayOff.set", plan, o{"days": off})
	for _, x := range rows("months") {
		typed = append(typed, only(x, o{"line": ids[x["line"].(string)], "note": mark}))
	}
	s.as(ana, "month.set", plan, o{"months": typed})
	for _, x := range rows("paychecks") {
		s.as(ana, "paycheck.set", plan, only(x, o{"income": ids["job"], "note": mark}))
	}
	s.as(ana, "sheet.make", plan, nil)

	f := s.ahead(ana, plan).Forecast
	want(t, "the year", f.Closing, figures.Closing)
	sheet := s.table(ana, "sheetPlan", plan)
	for _, w := range figures.Months {
		i := slices.IndexFunc(f.Months, func(m month) bool { return m.Month == w.Month })
		m := f.Months[i]
		want(t, w.Month, strings.Join([]string{m.In, m.Out, m.Saved, m.Left, m.Closing}, " "), strings.Join([]string{w.In, w.Out, w.Saved, w.Left, w.Closing}, " "))
		for key, amount := range w.Lines {
			at := slices.IndexFunc(m.Lines, func(l struct{ ID, Amount, Usual string }) bool { return l.ID == ids[key] })
			want(t, w.Month+" "+key, m.Lines[at].Amount, amount)
		}
		// The sheet is of twelve months from the present one
		column := "m" + w.Month
		if !slices.ContainsFunc(sheet.Columns, func(c sheets.Column) bool { return c.ID == column }) {
			continue
		}
		want(t, w.Month+" in the sheet", fmt.Sprint(at(sheet, "_balance", column).V), w.Closing)
		for key, amount := range w.Lines {
			want(t, w.Month+" "+key+" in the sheet", fmt.Sprint(at(sheet, ids[key], column).V), amount)
		}
	}
	want(t, "paydays", fmt.Sprint(len(f.Paydays)), fmt.Sprint(len(figures.Paydays)))
	for _, w := range figures.Paydays {
		key, period, _ := strings.Cut(w.ID, "_")
		i := slices.IndexFunc(f.Paydays, func(p payday) bool { return p.ID == ids[key]+"_"+period })
		if i < 0 {
			t.Errorf("no payday %s", w.ID)
			continue
		}
		p := f.Paydays[i]
		want(t, w.ID, p.Day+" "+p.Amount+" "+p.Usual, w.Day+" "+w.Amount+" "+w.Usual)
	}

	// Nobody else reads any of it, whatever they may do in the tenant
	d, err := budgetapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []uint64{owner, bo} {
		for _, e := range d.Parts.Entities {
			if res, err := data.Find(person(who), s.data, data.Query{Entity: e.ID}); err != nil || len(res.Records) > 0 {
				t.Errorf("%d reads %d of %s: %v", who, len(res.Records), e.ID, err)
			}
		}
		for _, q := range d.Manifest.Queries {
			var out any
			s.ask(who, q.Name, o{"plan": plan, "id": plan, "month": "2027-01", "today": "2027-01-04", "tomorrow": "2027-01-05"}, &out)
			if b, _ := json.Marshal(out); strings.Contains(string(b), mark) || strings.Contains(string(b), figures.Closing) || strings.Contains(string(b), plan) {
				t.Errorf("%s tells %d: %s", q.Name, who, b)
			}
		}
	}

	// What an administrator opens holds none of it: runs, jobs, logs, and
	// every stream but that of the records themselves
	kept := map[string]string{"a trace": s.kept()}
	logged.Lock()
	kept["a log"] = logged.String()
	logged.Unlock()
	if len(kept["a log"]) == 0 {
		t.Error("nothing was logged, so logs were not looked at")
	}
	for _, word := range []string{mark, "47.35", figures.Closing, "4210.35", "1475.25"} {
		for what, text := range kept {
			if strings.Contains(text, word) {
				t.Errorf("%s holds %s", what, word)
			}
		}
		for _, where := range s.inStreams(word) {
			if where != "EVT_1_rec" && where != "KV_PRJ_1_records_record" {
				t.Errorf("%s holds %s", where, word)
			}
		}
	}
}
