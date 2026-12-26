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
func (c *Condition) Holds(s State) bool {
	out, err := expr.Run(c.program, s.env())
	ok, _ := out.(bool)
	return err == nil && ok
}

// the tokens a condition is written in, the same pattern as the browser's
var tokens = regexp.MustCompile(`^(?:\s+|\d+(?:\.\d+)?|'[^'"\\]*'|"[^'"\\]*"|[A-Za-z][A-Za-z0-9]*|&&|\|\||[=!<>]=|[<>!+\-*/%().])`)

var (
	binary = map[string]bool{"&&": true, "||": true, "==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true, "+": true, "-": true, "*": true, "/": true, "%": true}
	names  = map[string]bool{"told": true, "day": true, "hour": true, "night": true, "dark": true, "greater": true, "lesser": true}
)

// Compile checks a condition and compiles it.
func Compile(src string) (*Condition, error) {
	if err := scan(src); err != nil {
		return nil, err
	}
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%q does not read as a condition: %s", src, firstLine(err))
	}
	c := &Condition{}
	if err := c.read(tree.Node, false); err != nil {
		return nil, fmt.Errorf("%q: %w", src, err)
	}
	c.program, err = expr.Compile(src, expr.Env(State{}.env()), expr.AsBool())
	if err != nil {
		return nil, fmt.Errorf("%q: %s", src, firstLine(err))
	}
	return c, nil
}

func firstLine(err error) string { return strings.SplitN(err.Error(), "\n", 2)[0] }

// scan refuses anything not written in a condition's tokens, and one
// comparison following another (1 < day < 3), which languages read apart.
func scan(src string) error {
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

func (c *Condition) read(n ast.Node, negated bool) error {
	switch n := n.(type) {
	case *ast.BoolNode, *ast.IntegerNode, *ast.FloatNode, *ast.StringNode:
		return nil
	case *ast.IdentifierNode:
		if !names[n.Value] {
			return fmt.Errorf("there is nothing called %q to read", n.Value)
		}
		return nil
	case *ast.UnaryNode:
		if n.Operator != "!" && n.Operator != "-" {
			return fmt.Errorf("%q cannot be used", n.Operator)
		}
		return c.read(n.Node, negated != (n.Operator == "!"))
	case *ast.BinaryNode:
		if !binary[n.Operator] {
			return fmt.Errorf("%q cannot be used", n.Operator)
		}
		if err := c.read(n.Left, negated); err != nil {
			return err
		}
		return c.read(n.Right, negated)
	case *ast.MemberNode:
		of, ok := n.Node.(*ast.IdentifierNode)
		name, named := n.Property.(*ast.StringNode)
		if !ok || !named || n.Optional || (of.Value != "done" && of.Value != "items") {
			return fmt.Errorf("only done.<step> and items.<item> can be read")
		}
		if of.Value == "items" {
			c.Items = append(c.Items, name.Value)
		} else if !negated {
			c.Steps = append(c.Steps, name.Value)
		} else {
			c.not = append(c.not, name.Value)
		}
		return nil
	}
	return fmt.Errorf("it may only read the state and compare it")
}
