// Package quote says what a graph's model call may cost before it is made,
// for work a person agrees to first: scans of a Volume (forge 84c-2) and
// models of a game (forge 394f-2).
package quote

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

// Quoter prices the calls of graphs with one Ask model node.
type Quoter struct {
	Config func() config.Reader
	// Graph is a graph as it is published for whoever asks.
	Graph func(args features.ServiceArgs, id string) (cognition.Graph, bool)
	// Price is what calls may cost whoever asks for them.
	Price func(ctx context.Context, p features.Principal, m aisettings.Model, t aisettings.Tokens, calls int) (credits.Quote, error)
}

// Call is what is put before the model beside the graph's own words.
type Call struct {
	Text     int // bytes
	Pictures int
}

// Why no call can be made.
const (
	NoModel    = "model_not_configured"
	NotAllowed = "model_not_allowed" // the model policy keeps it from this data
	NoPictures = "model_lacks_images"
)

// Quote is what calls may cost at most, in millionths of the currency, or
// with Credits of a hundred credits, as they are charged.
type Quote struct {
	Model   string // its title
	Refused string // one of the codes above, or empty
	Most    int64
	Least   int64 // the most the cheapest of them may cost
	Credits bool
	Left    int64 // with Credits
}

// asks is what a graph's model call is set to.
type asks struct {
	Level           string `json:"level"`
	Model           string `json:"model"`
	MaxOutputTokens int    `json:"maxOutputTokens"`
	ThinkingBudget  *int   `json:"thinkingBudget"`
}

// Of prices calls of a graph on data of a class.
func (q Quoter) Of(args features.ServiceArgs, graph string, class dataclass.Class, calls []Call) (Quote, error) {
	var none Quote
	r := q.Config()
	if r == nil {
		return none, errors.New("no settings to read")
	}
	g, ok := q.Graph(args, graph)
	if !ok {
		return none, fmt.Errorf("the graph %s is missing", graph)
	}
	var a asks
	words := 0
	for _, n := range g.Nodes {
		words += len(n.Config) // the instructions, and more
		if n.Type == "llm.complete" {
			_ = json.Unmarshal(n.Config, &a)
		}
	}
	models, err := config.Read[aisettings.Models](r, args, aisettings.ModelsID)
	if err != nil {
		return none, err
	}
	levels, err := config.Read[aisettings.Levels](r, args, aisettings.LevelsID)
	if err != nil {
		return none, err
	}
	level, ok := levels.Find(a.Level)
	if !ok {
		level, _ = levels.Find("")
	}
	model, ok := models.ByID(cmp.Or(a.Model, level.ModelRef))
	if !ok {
		return Quote{Refused: NoModel}, nil
	}
	policy, err := aisettings.ReadPolicy(r, args)
	if err != nil {
		return none, err
	}
	model, _, refused := policy.Decide(models, model, dataclass.Of(class))
	out := Quote{Model: cmp.Or(model.Title, model.ID)}
	if refused != nil {
		out.Refused = NotAllowed
		return out, nil
	}
	in := chatservice.ChatInput{Provider: model.Provider, Model: model.Model, ThinkingBudget: a.ThinkingBudget}
	if in.ThinkingBudget == nil {
		in.ThinkingBudget = level.ThinkingBudget
	}
	if most := cmp.Or(a.MaxOutputTokens, level.MaxOutputTokens); most > 0 {
		in.MaxTokens = &most
	}
	alike := map[Call]int{}
	for _, c := range calls {
		if c.Pictures > 0 && model.NoImages {
			out.Refused = NoPictures
			return out, nil
		}
		alike[c]++
	}
	first := true
	for c, count := range alike {
		in.System = strings.Repeat(" ", words+c.Text)
		in.Messages = []chatservice.Message{{Role: chatservice.RoleUser, Images: make([]chatservice.Image, c.Pictures)}}
		p, err := q.Price(args.Context(), args.Principal, model, usage.Most(model.Provider, in), count)
		if err != nil {
			return none, err
		}
		if each := p.Price / int64(count); first || each < out.Least {
			out.Least, first = each, false
		}
		out.Most, out.Credits, out.Left = out.Most+p.Price, p.Credits, p.Left
	}
	return out, nil
}

// usualImage is what an image model usually bills for one picture of about a
// thousand pixels a side, in output tokens. A call is held against more
// (usage), so this is said as "about".
const usualImage = 1300

// Images says about what pictures made by an image model cost on data of a
// class: model is the provider's name of it, and shown how many pictures it
// is given with each to go by.
func (q Quoter) Images(args features.ServiceArgs, model string, class dataclass.Class, count, shown int) (Quote, error) {
	var none Quote
	r := q.Config()
	if r == nil {
		return none, errors.New("no settings to read")
	}
	models, err := config.Read[aisettings.Models](r, args, aisettings.ModelsID)
	if err != nil {
		return none, err
	}
	i := slices.IndexFunc(models.Models, func(m aisettings.Model) bool { return m.Kind == "image" && m.Model == model })
	if i < 0 {
		return Quote{Refused: NoModel}, nil
	}
	m := models.Models[i]
	policy, err := aisettings.ReadPolicy(r, args)
	if err != nil {
		return none, err
	}
	out := Quote{Model: cmp.Or(m.Title, m.ID)}
	if policy.Check(m, dataclass.Of(class)) != nil {
		out.Refused = NotAllowed
		return out, nil
	}
	count = max(count, 1)
	p, err := q.Price(args.Context(), args.Principal, m, aisettings.Tokens{Input: 500 + shown*usualImage, Output: usualImage}, count)
	if err != nil {
		return none, err
	}
	out.Most, out.Least, out.Credits, out.Left = p.Price, p.Price/int64(count), p.Credits, p.Left
	return out, nil
}
