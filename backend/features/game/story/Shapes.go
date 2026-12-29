package story

import (
	"encoding/json"
	"math"
	"strings"
)

// ModelOf is the model id made of a list of shapes a model gave (forge
// 394f-2). What it may slip in and what changes nothing is put right: a
// color without its #, a number of segments that is none, more numbers than
// a shape has, words of its own beside a part. What is wrong otherwise is
// said, as of any model.
func ModelOf(id string, parts []any) (json.RawMessage, error) {
	tidied := make([]any, 0, len(parts))
	for _, p := range parts {
		if m, ok := p.(map[string]any); ok {
			tidied = append(tidied, tidy(m))
		} else {
			tidied = append(tidied, p)
		}
	}
	raw, err := json.Marshal(map[string]any{"id": id, "parts": tidied})
	if err != nil {
		return nil, err
	}
	m, err := ReadModel(id, raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

func tidy(p map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"shape", "size", "at", "turn", "scale", "color", "glow", "shine", "opacity", "rough", "flat"} {
		if v, ok := p[k]; ok && v != nil && v != "" {
			out[k] = v
		}
	}
	name, _ := out["shape"].(string)
	name = strings.ToLower(name)
	out["shape"] = name
	if size, ok := out["size"].([]any); ok {
		s := shapes[name]
		size = append([]any{}, size[:min(len(size), max(s.most, 1))]...)
		for i, v := range size {
			if n, ok := v.(float64); ok && i >= s.lengths {
				size[i] = min(max(math.Round(n), 3), maxSegments)
			}
		}
		out["size"] = size
	}
	for _, k := range []string{"color", "glow"} {
		if c, ok := out[k].(string); ok && c != "item" {
			out[k] = "#" + strings.ToLower(strings.TrimPrefix(c, "#"))
		}
	}
	if n, ok := out["shine"].(float64); ok {
		out["shine"] = min(max(n, 0), 20)
	}
	if n, ok := out["opacity"].(float64); ok && n >= 1 {
		delete(out, "opacity")
	}
	if on, _ := out["flat"].(bool); !on {
		delete(out, "flat")
	}
	for _, k := range []string{"at", "turn"} {
		if v, ok := out[k].([]any); ok && len(v) == 3 && v[0] == 0.0 && v[1] == 0.0 && v[2] == 0.0 {
			delete(out, k)
		}
	}
	return out
}
