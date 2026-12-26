// Package textexpr is the functions over text that expressions get, in
// prefabs' = expressions, graphs' Expression nodes and workflows' parameters
// (forge 68z-1).
package textexpr

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/expr-lang/expr"
)

// Functions:
//
//	plainMarkdown(markdown, max?)   the text without its Markdown on one line, for
//	                            a label, a title or an excerpt; cut after max
//	                            characters with an ellipsis. nil is empty
//	aiAmount(usd, credits, of?) what AI use cost, "$1.25" or, for who pays with AI
//	                            credits, "125 credits"; with of, "125 of 500 credits".
//	                            credits is a prefab's user.aiCredits or a graph's
//	                            *AI amounts* node (forge 250b-3)
var Functions = []expr.Option{
	expr.Function("plainMarkdown", func(p ...any) (any, error) {
		md := ""
		switch v := p[0].(type) {
		case nil:
		case string:
			md = v
		default:
			return nil, fmt.Errorf("plainMarkdown takes a text, not %T", v)
		}
		max := 0
		if len(p) > 1 {
			switch n := p[1].(type) {
			case int:
				max = n
			case float64:
				max = int(n)
			default:
				return nil, fmt.Errorf("plainMarkdown's length is a number, not %T", n)
			}
		}
		return text.Plain(md, max), nil
	}, new(func(any) string), new(func(any, any) string)),
	expr.Function("aiAmount", func(p ...any) (any, error) {
		usd, err := number(p[0])
		if err != nil {
			return nil, err
		}
		credits, _ := p[1].(bool)
		if len(p) < 3 {
			return amounts.Text(usd, credits), nil
		}
		of, err := number(p[2])
		if err != nil {
			return nil, err
		}
		return amounts.Of(usd, of, credits), nil
	}, new(func(any, any) string), new(func(any, any, any) string)),
}

// number is an amount in dollars; nil is none.
func number(v any) (float64, error) {
	switch n := v.(type) {
	case nil:
		return 0, nil
	case int:
		return float64(n), nil
	case int64:
		return float64(n), nil
	case float64:
		return n, nil
	case json.Number:
		return n.Float64()
	case string:
		return strconv.ParseFloat(n, 64)
	}
	return 0, fmt.Errorf("aiAmount takes a number of dollars, not %T", v)
}
