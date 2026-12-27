package story

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// Conditions: when a step is ready, when a person says something else. They
// are written in the language access rules use, cut down to what reads the
// state of play and compares it:
//
//	done.<step>    whether a step was reached
//	items.<item>   how many of an item the player holds
//	told           what the player told somebody, as the story keeps it
//	day, hour      the story's clock: days since it began, 0 to 24
//	night          the calendar night the moons follow
//	dark           whether it is night
//	greater, lesser  how much of each moon is lit, 0 to 1
//
// with && || ! == != < <= > >= + - * / %, parentheses, numbers, 'text',
// true and false. There are no calls, lists or anything that could change
// something. The browser reads the same conditions with its own small
// parser (frontend/engine/src/story/Condition.ts); testdata/conditions.json
// is what both must agree on.

// A goal of a world is said in the same language, over what can be seen of a
// player there instead of a story:
//
//	walked, flown      whether they set foot in the world, and flew in it
//	laid.<design>      whether one was laid out in the world
//	built.<design>     whether one was finished
//	handedIn.<contract>  whether they handed it in
//	pack.<material>    how much they carry
//	hold.<material>    how much the ships' holds have
//	food               how many rations they carry
//
// An id with dashes is written handedIn['first-job'].

// State is what a condition reads.
type State struct {
	Done    map[string]bool `json:"done"`
	Items   map[string]int  `json:"items"`
	Told    string          `json:"told"`
	Day     int             `json:"day"`
	Hour    float64         `json:"hour"`
	Night   int             `json:"night"`
	Dark    bool            `json:"dark"`
	Greater float64         `json:"greater"`
	Lesser  float64         `json:"lesser"`
}

func (s State) env() map[string]any {
	if s.Done == nil {
		s.Done = map[string]bool{}
	}
	if s.Items == nil {
		s.Items = map[string]int{}
	}
	return map[string]any{"done": s.Done, "items": s.Items, "told": s.Told, "day": s.Day, "hour": s.Hour, "night": s.Night, "dark": s.Dark, "greater": s.Greater, "lesser": s.Lesser}
}

// WorldState is what a goal of a world reads.
type WorldState struct {
	Walked   bool               `json:"walked"`
	Flown    bool               `json:"flown"`
	Laid     map[string]bool    `json:"laid"`
	Built    map[string]bool    `json:"built"`
	HandedIn map[string]bool    `json:"handedIn"`
	Pack     map[string]float64 `json:"pack"`
	Hold     map[string]float64 `json:"hold"`
	Food     float64            `json:"food"`
}

func (s WorldState) env() map[string]any {
	some := func(m map[string]bool) map[string]bool {
		if m == nil {
			return map[string]bool{}
		}
		return m
	}
	much := func(m map[string]float64) map[string]float64 {
		if m == nil {
			return map[string]float64{}
		}
		return m
	}
	return map[string]any{"walked": s.Walked, "flown": s.Flown, "laid": some(s.Laid), "built": some(s.Built), "handedIn": some(s.HandedIn), "pack": much(s.Pack), "hold": much(s.Hold), "food": s.Food}
}

// Condition is a compiled condition.
type Condition struct {
	program *vm.Program
	// Steps are the steps it waits for: those it reads other than to ask
	// that they were not reached.
	Steps []string
	Items []string
	not   []string // the steps it asks were not reached
}

// Holds reports whether the condition is true of a state.
func (c *Condition) Holds(s State) bool { return holds(c.program, s.env()) }

func holds(program *vm.Program, env map[string]any) bool {
	out, err := expr.Run(program, env)
	ok, _ := out.(bool)
	return err == nil && ok
}

// Goal is a compiled goal of a world.
type Goal struct {
	program *vm.Program
	Reads   map[string][]string // the ids it reads, by what of: built, handedIn, pack, ...
}

// Holds reports whether the goal is reached.
func (g *Goal) Holds(s WorldState) bool { return holds(g.program, s.env()) }

// the tokens a condition is written in, the same patterns as the browser's
var tokens = regexp.MustCompile(`^(?:\s+|\d+(?:\.\d+)?|'[^'"\\]*'|"[^'"\\]*"|[A-Za-z][A-Za-z0-9]*|&&|\|\||[=!<>]=|[<>!+\-*/%().])`)
var quotedTokens = regexp.MustCompile(strings.Replace(tokens.String(), `().])`, `().[\]])`, 1))

// facts are what one kind of condition may read.
type facts struct {
	names  map[string]bool // facts by name
	of     map[string]bool // things known by an id
	such   string
	tokens *regexp.Regexp
	env    map[string]any
}

var storyFacts = facts{
	names:  map[string]bool{"told": true, "day": true, "hour": true, "night": true, "dark": true, "greater": true, "lesser": true},
	of:     map[string]bool{"done": true, "items": true},
	such:   "done.<step> and items.<item>",
	tokens: tokens,
	env:    State{}.env(),
}

var worldFacts = facts{
	names:  map[string]bool{"walked": true, "flown": true, "food": true},
	of:     map[string]bool{"laid": true, "built": true, "handedIn": true, "pack": true, "hold": true},
	such:   "laid.<design>, built.<design>, handedIn.<contract>, pack.<material> and hold.<material>",
	tokens: quotedTokens,
	env:    WorldState{}.env(),
}

var (
	binary = map[string]bool{"&&": true, "||": true, "==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true, "+": true, "-": true, "*": true, "/": true, "%": true}
)

// Compile checks a condition and compiles it.
func Compile(src string) (*Condition, error) {
	c := &Condition{}
	var err error
	c.program, err = compile(src, storyFacts, func(of, id string, negated bool) {
		switch {
		case of == "items":
			c.Items = append(c.Items, id)
		case negated:
			c.not = append(c.not, id)
		default:
			c.Steps = append(c.Steps, id)
		}
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// CompileGoal checks a goal of a world and compiles it.
func CompileGoal(src string) (*Goal, error) {
	g := &Goal{Reads: map[string][]string{}}
	var err error
	g.program, err = compile(src, worldFacts, func(of, id string, _ bool) { g.Reads[of] = append(g.Reads[of], id) })
	if err != nil {
		return nil, err
	}
	return g, nil
}

// compile checks and compiles, telling reads each id it reads and whether it
// asks that it is not so.
func compile(src string, f facts, reads func(of, id string, negated bool)) (*vm.Program, error) {
	if err := scan(src, f.tokens); err != nil {
		return nil, err
	}
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%q does not read as a condition: %s", src, firstLine(err))
	}
	if err := f.read(tree.Node, false, reads); err != nil {
		return nil, fmt.Errorf("%q: %w", src, err)
	}
	program, err := expr.Compile(src, expr.Env(f.env), expr.AsBool())
	if err != nil {
		return nil, fmt.Errorf("%q: %s", src, firstLine(err))
	}
	return program, nil
}

func firstLine(err error) string { return strings.SplitN(err.Error(), "\n", 2)[0] }

// scan refuses anything not written in a condition's tokens, and one
// comparison following another (1 < day < 3), which languages read apart.
func scan(src string, tokens *regexp.Regexp) error {
	if strings.TrimSpace(src) == "" {
		return fmt.Errorf("a condition is empty")
	}
	compared := []bool{false}
	for rest, last := src, ""; rest != ""; {
		t := tokens.FindString(rest)
		if t == "" || last+t == "//" || last+t == "/*" || last+t == "**" {
			return fmt.Errorf("%q: %q has no place in a condition", src, rest[:1])
		}
		rest, last = rest[len(t):], t
		switch t {
		case "(":
			compared = append(compared, false)
		case ")":
			if len(compared) > 1 {
				compared = compared[:len(compared)-1]
			}
		case "&&", "||":
			compared[len(compared)-1] = false
		case "==", "!=", "<", "<=", ">", ">=":
			if compared[len(compared)-1] {
				return fmt.Errorf("%q compares three things at once; use && between two comparisons", src)
			}
			compared[len(compared)-1] = true
		}
	}
	return nil
}

func (f facts) read(n ast.Node, negated bool, reads func(of, id string, negated bool)) error {
	switch n := n.(type) {
	case *ast.BoolNode, *ast.IntegerNode, *ast.FloatNode, *ast.StringNode:
		return nil
	case *ast.IdentifierNode:
		if !f.names[n.Value] {
			return fmt.Errorf("there is nothing called %q to read", n.Value)
		}
		return nil
	case *ast.UnaryNode:
		if n.Operator != "!" && n.Operator != "-" {
			return fmt.Errorf("%q cannot be used", n.Operator)
		}
		return f.read(n.Node, negated != (n.Operator == "!"), reads)
	case *ast.BinaryNode:
		if !binary[n.Operator] {
			return fmt.Errorf("%q cannot be used", n.Operator)
		}
		if err := f.read(n.Left, negated, reads); err != nil {
			return err
		}
		return f.read(n.Right, negated, reads)
	case *ast.MemberNode:
		of, ok := n.Node.(*ast.IdentifierNode)
		name, named := n.Property.(*ast.StringNode)
		if !ok || !named || n.Optional || !f.of[of.Value] {
			return fmt.Errorf("only %s can be read", f.such)
		}
		reads(of.Value, name.Value, negated)
		return nil
	}
	return fmt.Errorf("it may only read the state and compare it")
}
