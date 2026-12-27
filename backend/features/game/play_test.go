package game_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// A play is a file of commands with what the server answers each, every
// event they make and what play's projections hold at the end. It is played
// again on a server of its own and must come out as it is written:
//
//	# what this is about
//	game.createWorld "" by 1 {"name":"Moon"}
//	  -> 200 <1>
//	game.startShip "s1" by 1 {"world":"<1>","design":"gnat",…}
//	  -> 422 why not
//
// <1> is the first id the server made, <surge> the surge of now and
// <surge-5> five before it, and <time> any time. A command written with no
// answer yet takes whatever comes.
//
// GAME_PLAYS=<folder> plays another folder's, GAME_FILES=<folder> on the game
// whose files it holds (its worlds name the game), and GAME_RECORD=1 writes
// each play again from what came.

// patience is how long a command that will be taken later is tried: a load
// in a forge takes its time.
const patience = 90 * time.Second

type playStep struct {
	comment string
	line    string // the command as written
	typ     string
	target  string
	user    uint64
	args    string
	want    string // the answer, "" for whatever comes
}

var (
	playLine   = regexp.MustCompile(`^(\S+) "([^"]*)" by (\d+) (.*)$`)
	madeID     = regexp.MustCompile(`<\d+>`)
	surgeNamed = regexp.MustCompile(`<surge(?:-(\d+))?>`)
	timeSaid   = regexp.MustCompile(`\d+ s (?:left|to go|ago)|\d{4}-\d\d-\d\dT[0-9:.]+Z|\b\d{13}\b`)
)

func TestPlays(t *testing.T) {
	dir := cmp.Or(os.Getenv("GAME_PLAYS"), "testdata/plays")
	names, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no plays in %s: %v", dir, err)
	}
	var gameFiles files
	rules := game.BuiltIn()
	if from := os.Getenv("GAME_FILES"); from != "" {
		if gameFiles, err = story.ReadPaths(os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
		if rules, err = story.Load(os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		t.Run(strings.TrimSuffix(filepath.Base(name), ".txt"), func(t *testing.T) {
			t.Parallel() // most of its time is waiting for a forge
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			st := newStack(t)
			if gameFiles != nil {
				made := st.ok("game.create", rules.ID, obj{"title": rules.Title, "files": gameFiles})
				if made.Target != rules.ID {
					t.Fatalf("the game is %s", made.Target)
				}
				st.files(rules.ID) // every part has arrived
			}
			p := &play{st: st, ids: map[string]string{}, rules: rules}
			got := p.run(string(raw))
			if os.Getenv("GAME_RECORD") != "" {
				if err := os.WriteFile(name, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			was, now := strings.Split(string(raw), "\n"), strings.Split(got, "\n")
			for i, shown := 0, 0; i < max(len(was), len(now)) && shown < 3; i++ {
				a, b := lineAt(was, i), lineAt(now, i)
				if a != b {
					t.Errorf("line %d\n  was %s\n  now %s", i+1, a, b)
					shown++
				}
			}
		})
	}
}

func lineAt(lines []string, i int) string {
	if i >= len(lines) {
		return "(nothing)"
	}
	return lines[i]
}

type play struct {
	st    *stack
	ids   map[string]string // what is written, by what it is
	rules *story.Package
}

func (p *play) run(written string) string {
	p.st.t.Helper()
	var out []string
	for _, s := range playSteps(p.st.t, written) {
		if s.comment != "" {
			out = append(out, s.comment)
			continue
		}
		answer, went := p.send(s)
		out = append(out, s.line, answer)
		if !went {
			break // what follows is about something else
		}
	}
	events, err := playEvents(p.st)
	if err != nil {
		p.st.t.Fatal(err)
	}
	out = append(append(out, "", "Events"), events...)
	for _, id := range playProjections {
		out = append(append(out, "", id), projected(p.st, id)...)
	}
	return p.named(strings.Join(out, "\n")) + "\n"
}

// send sends a step until it is answered as written, or for as long as that
// may take; false when it never was.
func (p *play) send(s playStep) (string, bool) {
	p.st.t.Helper()
	args := surgeNamed.ReplaceAllStringFunc(p.real(s.args), func(said string) string {
		before, _ := strconv.ParseInt(surgeNamed.FindStringSubmatch(said)[1], 10, 64)
		n := strconv.FormatInt(time.Now().Unix()/int64(p.rules.World.Surge.Every)-before, 10)
		p.ids[n] = said
		return n
	})
	deadline := time.Now().Add(patience)
	for {
		for _, id := range playProjections { // a command decides by what they hold
			if err := p.st.p.Settle(p.st.t.Context(), 1, id); err != nil {
				p.st.t.Fatal(err)
			}
		}
		res := p.st.send(s.user, s.typ, p.real(s.target), json.RawMessage(args))
		answer := p.answer(s, res)
		if s.want == "" || answer == s.want {
			return answer, true
		}
		taken := res.Common.Code < 300
		if wanted := strings.HasPrefix(s.want, "  -> 200"); taken || !wanted || time.Now().After(deadline) {
			return answer, taken == wanted
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (p *play) answer(s playStep, res bus.Result) string {
	answer := "  -> " + fmt.Sprint(res.Common.Code)
	if res.Common.Code >= 300 {
		return p.named(answer + " " + strings.ReplaceAll(res.Common.Message, "\n", " "))
	}
	if s.target == "" && p.ids[res.Target] == "" {
		p.ids[res.Target] = cmp.Or(madeID.FindString(s.want), fmt.Sprintf("<%d>", len(p.ids)+1))
	}
	if s.target == "" {
		answer += " " + p.ids[res.Target]
	}
	return answer
}

// real puts the ids that were made in place of how they are written.
func (p *play) real(written string) string {
	for id, name := range p.ids {
		written = strings.ReplaceAll(written, name, id)
	}
	return written
}

// named writes made ids and times as a play does.
func (p *play) named(s string) string {
	for id, name := range p.ids {
		s = regexp.MustCompile(`\b`+id+`\b`).ReplaceAllString(s, name)
	}
	return timeSaid.ReplaceAllStringFunc(s, func(said string) string {
		_, after, _ := strings.Cut(said, " s ")
		return strings.TrimSpace("<time> " + after)
	})
}

// playSteps reads a play up to its events.
func playSteps(t *testing.T, written string) []playStep {
	t.Helper()
	var out []playStep
	for i, line := range strings.Split(written, "\n") {
		if line == "" {
			break
		}
		if strings.HasPrefix(line, "#") {
			out = append(out, playStep{comment: line})
			continue
		}
		if strings.HasPrefix(line, "  -> ") && len(out) > 0 {
			out[len(out)-1].want = line
			continue
		}
		m := playLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("line %d is no command: %s", i+1, line)
		}
		user, _ := strconv.ParseUint(m[3], 10, 64)
		out = append(out, playStep{line: line, typ: m[1], target: m[2], user: user, args: m[4]})
	}
	return out
}

var playProjections = []string{game.ShipsProjector, game.PacksProjector, game.PlayersProjector, game.CropsProjector, game.WildlifeProjector, game.WrecksProjector, game.SurgesProjector}

// projected is what a projection holds, a line to a key.
func projected(st *stack, id string) []string {
	st.t.Helper()
	ctx, cancel := context.WithTimeout(st.t.Context(), 30*time.Second)
	defer cancel()
	if err := st.p.Settle(ctx, 1, id); err != nil {
		st.t.Fatal(err)
	}
	kv, err := st.p.Bucket(ctx, 1, id)
	if err != nil {
		st.t.Fatal(err)
	}
	keys, err := kv.Keys(ctx)
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		st.t.Fatal(err)
	}
	slices.Sort(keys)
	var out []string
	for _, key := range keys {
		if v, ok, err := st.p.Get(ctx, 1, id, key); err == nil && ok {
			out = append(out, key+" "+string(v.Value))
		}
	}
	return out
}

// playEvents are the events of play in the order they were committed.
func playEvents(st *stack) ([]string, error) {
	ctx, cancel := context.WithTimeout(st.t.Context(), 30*time.Second)
	defer cancel()
	s, err := st.p.JetStream().Stream(ctx, live.StreamName(1, game.Area))
	if err != nil {
		return nil, nil // nothing was played
	}
	info, err := s.Info(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for seq := info.State.FirstSeq; info.State.Msgs > 0 && seq <= info.State.LastSeq; seq++ {
		m, err := s.GetMsg(ctx, seq)
		if err != nil {
			return nil, err
		}
		var e struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(m.Data, &e); err != nil {
			return nil, err
		}
		out = append(out, m.Subject+" "+string(e.Data))
	}
	return out, nil
}
