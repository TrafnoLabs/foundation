// Package workflows holds what the workflows library app (forge 50a) needs
// that blueprints cannot do: expanding a step's parameters, whose strings
// may hold {{ expressions }} over the item being worked on, and the
// built-in steps' catalog. The engine itself is the app's graphs.
package workflows

import (
	"encoding/json"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/text/textexpr"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// Context is what a step's expressions read: the item being worked on
// ($json), the run's trigger data ($trigger), every earlier step's last
// output by its name ($node["Name"].json, with .items for all of them),
// the clock ($now) and the workflow's variables ($vars).
type Context struct {
	JSON    any            `json:"json"`
	Trigger any            `json:"trigger"`
	Nodes   map[string]any `json:"nodes"`
	Vars    map[string]any `json:"vars"`
	Now     time.Time      `json:"-"`
}

// Problem is an expression that could not be evaluated, at its path in
// the parameters (body.to, items.0.name).
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

var tmpl = regexp.MustCompile(`\{\{(.*?)\}\}`)

// whole matches a string that is one expression and nothing else: its
// value keeps its type (a number, a list, an object).
var whole = regexp.MustCompile(`^\s*\{\{(.*?)\}\}\s*$`)

// Expand evaluates every {{ expression }} in params against c: a string
// that is one expression becomes its value, with its type; other strings
// get each expression's value written in. Values that are not strings are
// walked. An expression that fails leaves its text as it was and adds a
// problem, so a step can say what is wrong rather than run with a guess.
func Expand(params any, c Context) (any, []Problem) {
	env := c.env()
	var problems []Problem
	var walk func(v any, path string) any
	walk = func(v any, path string) any {
		switch t := v.(type) {
		case string:
			return expandString(t, env, path, &problems)
		case map[string]any:
			out := make(map[string]any, len(t))
			for k, x := range t {
				out[k] = walk(x, join(path, k))
			}
			return out
		case []any:
			out := make([]any, len(t))
			for i, x := range t {
				out[i] = walk(x, join(path, fmt.Sprint(i)))
			}
			return out
		}
		return v
	}
	return walk(params, ""), problems
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func expandString(s string, env map[string]any, path string, problems *[]Problem) any {
	if !strings.Contains(s, "{{") {
		return s
	}
	if m := whole.FindStringSubmatch(s); m != nil && !strings.Contains(m[1], "}}") && strings.Count(s, "{{") == 1 {
		v, err := Eval(m[1], env)
		if err != nil {
			*problems = append(*problems, Problem{Path: path, Message: err.Error()})
			return s
		}
		return v
	}
	return tmpl.ReplaceAllStringFunc(s, func(m string) string {
		src := tmpl.FindStringSubmatch(m)[1]
		v, err := Eval(src, env)
		if err != nil {
			*problems = append(*problems, Problem{Path: path, Message: err.Error()})
			return m
		}
		return text(v)
	})
}

// text writes a value into a string: nothing for nil, JSON for lists and
// objects.
func text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case map[string]any, []any:
		raw, _ := json.Marshal(t)
		return string(raw)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprint(int64(t))
		}
	}
	return fmt.Sprint(v)
}

func (c Context) env() map[string]any {
	now := c.Now
	if now.IsZero() {
		now = time.Now()
	}
	nodes := c.Nodes
	if nodes == nil {
		nodes = map[string]any{}
	}
	vars := c.Vars
	if vars == nil {
		vars = map[string]any{}
	}
	env := map[string]any{
		"$json": c.JSON, "$trigger": c.Trigger, "$node": nodes, "$vars": vars,
		"$now": now.UTC().Format(time.RFC3339), "$today": now.UTC().Format("2006-01-02"),
	}
	for k, f := range functions(now) {
		env[k] = f
	}
	return env
}

var programs sync.Map // source → *vm.Program

// compiled reads one expression, kept once read.
func compiled(src string) (*vm.Program, error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return nil, fmt.Errorf("an empty expression")
	}
	if v, ok := programs.Load(src); ok {
		return v.(*vm.Program), nil
	}
	p, err := expr.Compile(src, append(append([]expr.Option{expr.AllowUndefinedVariables()}, decimal.Functions...), textexpr.Functions...)...)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", src, firstLine(err.Error()))
	}
	programs.Store(src, p)
	return p, nil
}

// Eval evaluates one expression (without its braces) over env, with the
// language's own functions and the workflow functions.
func Eval(src string, env map[string]any) (any, error) {
	src = strings.TrimSpace(src)
	p, err := compiled(src)
	if err != nil {
		return nil, err
	}
	v, err := expr.Run(p, env)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", src, firstLine(err.Error()))
	}
	return v, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
