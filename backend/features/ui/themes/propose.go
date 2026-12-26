package themes

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("ui").Tags("themes")

// ProposeGraph is the editable built-in graph that proposes a theme from a
// person's words or their picture's colours (forge 82g-2).
const ProposeGraph = "themePropose"

//go:embed themePropose.json
var proposeJSON []byte

// Limits of what a proposal is asked with.
const (
	maxWords  = 500
	maxColors = 12
)

// Proposal is what the graph gives: a theme to look at, not one that is
// kept. Its Shape is checked; what cannot be read is the editor's to
// correct before it sets it.
type Proposal struct {
	Title  string `json:"title"`
	Why    string `json:"why"`
	Tokens Tokens `json:"tokens"`
}

// proposed reads what the graph gave over the theme it changes: only the
// tokens it was asked for, and only those that are what they must be.
func proposed(raw json.RawMessage, from Tokens) (Proposal, bool) {
	var p Proposal
	var said struct {
		Title, Why  string
		Mode        *string
		Background  *string
		Surface     *string
		Text        *string
		Quiet       *string
		Accent      *string
		AccentText  *string
		Line        *string
		Success     *string
		Warning     *string
		Danger      *string
		Radius      *float64
		BodyFont    *string
		HeadingFont *string
	}
	if json.Unmarshal(raw, &said) != nil || said.Background == nil || said.Accent == nil {
		return p, false
	}
	t := from
	// The optional colours were worked out for other ones
	t.Second, t.Bar, t.Button, t.ButtonText, t.Chart = "", "", "", "", nil
	for _, s := range []struct {
		to   *string
		from *string
	}{{&t.Mode, said.Mode}, {&t.Background, said.Background}, {&t.Surface, said.Surface}, {&t.Text, said.Text}, {&t.Quiet, said.Quiet}, {&t.Accent, said.Accent}, {&t.AccentText, said.AccentText},
		{&t.Line, said.Line}, {&t.Success, said.Success}, {&t.Warning, said.Warning}, {&t.Danger, said.Danger}, {&t.BodyFont, said.BodyFont}, {&t.HeadingFont, said.HeadingFont}} {
		if s.from != nil {
			*s.to = strings.TrimSpace(*s.from)
		}
	}
	if said.Radius != nil {
		t.Radius = min(MaxRadius, max(0, int(*said.Radius)))
	}
	if t.Density == "" {
		t.Density = "comfortable"
	}
	if len(Shape(t)) > 0 {
		return p, false
	}
	title, err := titleOf(said.Title)
	if err != nil {
		title = ""
	}
	return Proposal{Title: title, Why: strings.TrimSpace(said.Why), Tokens: t}, true
}

func contributePropose(reg *extensions.Registry, run func() *engine.Engine) {
	var g cognition.Graph
	if err := json.Unmarshal(proposeJSON, &g); err != nil {
		panic("themes: the proposal graph: " + err.Error()) // embedded, so a test catches it
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: ProposeGraph, Order: 170, Source: source}, Graph: g, Editable: true})

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: "theme.propose", Source: source}, Title: "Propose a theme",
		Description: "Asks the model for a theme from {words}, a picture's main {colors} or both, changing {tokens} when given, by the editable graph themePropose. Ends with a result event {title, why, tokens}. Nothing is kept: set it with theme.set or theme.create.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			if c.Principal.Kind != features.PrincipalUser {
				return c.Fail(http.StatusForbidden, log.Code("access_denied").Errorf("only people make themes"))
			}
			var a struct {
				Words  string
				Colors []string
				Tokens *Tokens
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_params").Errorf("say what the theme should be like"))
			}
			a.Words = strings.TrimSpace(a.Words)
			for _, x := range a.Colors {
				if !hex6.MatchString(x) {
					return c.Fail(http.StatusBadRequest, log.Code("invalid_params").Errorf("%q is not a colour such as #1f6f75", x))
				}
			}
			if a.Words == "" && len(a.Colors) == 0 || len([]rune(a.Words)) > maxWords || len(a.Colors) > maxColors || a.Tokens != nil && len(Shape(*a.Tokens)) > 0 {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_params").Errorf("say what the theme should be like, in at most %d characters, or choose a picture", maxWords))
			}
			e := run()
			if e == nil {
				return c.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Errorf("themes cannot be proposed here"))
			}
			colors := make([]any, len(a.Colors))
			for i, x := range a.Colors {
				colors[i] = x
			}
			from := Tokens{Mode: "light", Density: "comfortable", BodyFont: "standard", HeadingFont: "standard", Radius: 8}
			in := cognition.Values{"words": a.Words, "colors": colors, "tokens": nil}
			if a.Tokens != nil {
				from = *a.Tokens
				raw, _ := json.Marshal(from)
				var m any
				_ = json.Unmarshal(raw, &m)
				in["tokens"] = m
			}
			args := c.ServiceArgs
			args.Meta = args.Meta.WithFeature("theme-propose")
			res, err := e.Run(engine.RunArgs{ServiceArgs: args, GraphID: ProposeGraph, Event: cognition.EventCall, Inputs: in, Trigger: "theme"})
			if err != nil {
				return c.Fail(http.StatusBadGateway, log.Code("theme_not_proposed").Wrapf(err, "propose a theme"))
			}
			if msg, _ := res.Outputs["error"].(string); msg != "" { // the model's failure, as the person may read it
				return c.Fail(http.StatusBadGateway, log.Code("theme_not_proposed").Public(msg).Errorf("propose a theme: %s", msg))
			}
			raw, _ := json.Marshal(res.Outputs["proposal"])
			p, ok := proposed(raw, from)
			if !ok {
				return c.Fail(http.StatusBadGateway, log.Code("theme_not_proposed").Public("The model did not give a whole theme. Try again, or say it another way.").Errorf("the proposal is not a theme"))
			}
			c.Emit("result", p)
			return nil
		},
	})
}
