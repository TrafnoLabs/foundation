package story

import (
	"reflect"
	"slices"
	"strings"
)

// conditionText is what a Schema's Of says of a text that is a condition.
const conditionText = "condition"

// Schema is what a kind's file holds, for a form over it. It is read from
// the Go type, so it is never out of date.
type Schema struct {
	Type string `json:"type"` // object, map, list, text, number, integer or bool

	Properties map[string]*Schema `json:"properties,omitempty"` // an object's
	Order      []string           `json:"order,omitempty"`      // their names, as they are written down
	Required   []string           `json:"required,omitempty"`   // those that may not be left out
	Items      *Schema            `json:"items,omitempty"`      // each one of a list
	Length     int                `json:"length,omitempty"`     // of a list that always has as many
	Values     *Schema            `json:"values,omitempty"`     // each one of a map

	// Of is the kind of part a text names, a list's or a map's texts too (a
	// field's tag says it), or condition or goal.
	Of string   `json:"of,omitempty"`
	In []string `json:"in,omitempty"` // the only values a text may have
	// Same is how many objects out the one it holds again is: 1 is the
	// object it is a field of.
	Same int `json:"same,omitempty"`
}

// Schema is what the kind's file holds.
func (k Kind) Schema() *Schema {
	v, _ := k.new()
	return schemaOf(reflect.TypeOf(v), "", nil)
}

func schemaOf(t reflect.Type, tag reflect.StructTag, in []reflect.Type) *Schema {
	of := tag.Get("of")
	switch t.Kind() {
	case reflect.Pointer:
		return schemaOf(t.Elem(), tag, in)
	case reflect.Struct:
		if i := slices.Index(in, t); i >= 0 {
			return &Schema{Type: "object", Same: len(in) - i}
		}
		out := &Schema{Type: "object", Properties: map[string]*Schema{}}
		for _, f := range reflect.VisibleFields(t) {
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			out.Properties[name] = schemaOf(f.Type, f.Tag, append(slices.Clone(in), t))
			out.Order = append(out.Order, name)
			if options != "omitempty" {
				out.Required = append(out.Required, name)
			}
		}
		return out
	case reflect.Map:
		return &Schema{Type: "map", Values: schemaOf(t.Elem(), "", in), Of: of}
	case reflect.Slice:
		return &Schema{Type: "list", Items: schemaOf(t.Elem(), tag, in)}
	case reflect.Array:
		return &Schema{Type: "list", Items: schemaOf(t.Elem(), tag, in), Length: t.Len()}
	case reflect.Float64:
		return &Schema{Type: "number"}
	case reflect.Int:
		return &Schema{Type: "integer"}
	case reflect.Bool:
		return &Schema{Type: "bool"}
	}
	return &Schema{Type: "text", Of: of, In: strings.Fields(tag.Get("in"))}
}
