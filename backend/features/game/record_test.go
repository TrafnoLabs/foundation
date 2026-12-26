package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// With GAME_RECORDING=<folder> each test writes what the server answered and
// did to <folder>/<test>.txt: every command with its outcome, every event of
// play, and what the projections hold at the end, with made ids and times
// named by their order. Rules moved into a game's parts must leave these
// files as they were; compare two runs with diff.

// What a run's recording holds so far
type recording struct {
	lines []string
	last  string // the command sent last, so that one tried until it is taken counts once
}

var playProjections = []string{game.ShipsProjector, game.PacksProjector, game.PlayersProjector, game.CropsProjector, game.WildlifeProjector, game.WrecksProjector, game.SurgesProjector}

func (st *stack) sent(user uint64, typ, target string, args json.RawMessage, res bus.Result) {
	if st.rec == nil {
		return
	}
	cmd := fmt.Sprintf("%s %q by %d %s", typ, target, user, args)
	line := cmd + "\n  -> " + fmt.Sprint(res.Common.Code)
	if res.Common.Code >= 300 {
		line += " " + res.Common.Message
	}
	if cmd == st.rec.last {
		st.rec.lines = st.rec.lines[:len(st.rec.lines)-1]
	}
	st.rec.last = cmd
	st.rec.lines = append(st.rec.lines, line)
}

func (st *stack) record(js jetstream.JetStream) {
	dir := os.Getenv("GAME_RECORDING")
	if dir == "" {
		return
	}
	st.rec = &recording{}
	name := filepath.Join(dir, strings.ReplaceAll(st.t.Name(), "/", "_")+".txt")
	st.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		events, err := playEvents(ctx, js)
		if err != nil {
			st.t.Errorf("recording: %v", err)
			return
		}
		if len(events) == 0 {
			return // nothing was played
		}
		out := append(append(st.rec.lines, "", "Events"), events...)
		for _, id := range playProjections {
			if err := st.p.Settle(ctx, 1, id); err != nil {
				st.t.Errorf("recording %s: %v", id, err)
				return
			}
			kv, err := st.p.Bucket(ctx, 1, id)
			if err != nil {
				st.t.Errorf("recording %s: %v", id, err)
				return
			}
			keys, err := kv.Keys(ctx)
			if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
				st.t.Errorf("recording %s: %v", id, err)
				return
			}
			sort.Strings(keys)
			out = append(out, "", id)
			for _, key := range keys {
				if v, ok, err := st.p.Get(ctx, 1, id, key); err == nil && ok {
					out = append(out, key+" "+string(v.Value))
				}
			}
		}
		if err := os.WriteFile(name, []byte(named(strings.Join(out, "\n"))+"\n"), 0o644); err != nil {
			st.t.Error(err)
		}
	})
}

// Every event of play in the order they were committed
func playEvents(ctx context.Context, js jetstream.JetStream) ([]string, error) {
	s, err := js.Stream(ctx, live.StreamName(1, game.Area))
	if err != nil {
		return nil, nil
	}
	info, err := s.Info(ctx)
	if err != nil {
		return nil, err
	}
	if info.State.Msgs == 0 {
		return nil, nil
	}
	var out []string
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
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

// A surge is numbered by the clock
var surge = regexp.MustCompile(`"surge":(\d+)`)

var made = regexp.MustCompile(`\d+ s left|\d{4}-\d\d-\d\dT[0-9:.]+Z|\b[a-z]?\d{13,}\b`)

// named gives made ids and times names by the order they first come in; a
// time is only a time, since how far apart two are differs from run to run.
func named(s string) string {
	surges := map[string]bool{}
	for _, m := range surge.FindAllStringSubmatch(s, -1) {
		if n := m[1]; !surges[n] {
			surges[n] = true
			s = regexp.MustCompile(`\b`+n+`\b`).ReplaceAllString(s, fmt.Sprintf("<surge %d>", len(surges)))
		}
	}
	ids := map[string]string{}
	return made.ReplaceAllStringFunc(s, func(id string) string {
		if strings.HasSuffix(id, " s left") {
			return "<time> left"
		}
		if len(id) == 13 || strings.Contains(id, "T") {
			return "<time>"
		}
		if ids[id] == "" {
			ids[id] = fmt.Sprintf("<%d>", len(ids)+1)
		}
		return ids[id]
	})
}
