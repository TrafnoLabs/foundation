package textexpr

import (
	"testing"

	"github.com/expr-lang/expr"
)

func TestPlainText(t *testing.T) {
	env := map[string]any{"msg": map[string]any{"text": "**Look** at [this](https://example.com) `x`"}}
	for src, want := range map[string]any{
		`plainMarkdown(msg.text)`:               "Look at this x",
		`plainMarkdown(msg.text, 7)`:            "Look at…",
		`plainMarkdown(msg.gone)`:               "",
		`split(plainMarkdown("_a_ b"), " ")[0]`: "a",
		`aiAmount(0.42, false)`:                 "$0.42",
		`aiAmount(0.42, msg.gone, 5)`:           "$0.42 of $5.00",
		`aiAmount(msg.gone, true, 5)`:           "0 of 500 credits",
	} {
		p, err := expr.Compile(src, append([]expr.Option{expr.Env(map[string]any{"msg": map[string]any{}})}, Functions...)...)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got, err := expr.Run(p, env); err != nil || got != want {
			t.Errorf("%s = %v (%v), want %v", src, got, err, want)
		}
	}
}
