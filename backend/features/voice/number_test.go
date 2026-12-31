package voice

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

func TestNumber(t *testing.T) {
	for in, want := range map[string][2]string{
		"(512) 555-0123":           {"+15125550123", ""},
		"512.555.0123 x204":        {"+15125550123", "204"},
		"1-512-555-0123 ext. 7":    {"+15125550123", "7"},
		"+1 512 555 0123,9":        {"+15125550123", "9"},
		"tel:+15125550123;ext=33":  {"+15125550123", "33"},
		"+44 (0)20 7946 0000":      {"+442079460000", ""},
		"0044 20 7946 0000":        {"+442079460000", ""},
		" +49 30/901820 ":          {"+4930901820", ""},
		"+15125550123 extension 5": {"+15125550123", "5"},
	} {
		n, ext, err := Number(in)
		if err != nil || n != want[0] || ext != want[1] {
			t.Errorf("%q: %s %s %v, want %v", in, n, ext, err, want)
		}
	}
	for _, in := range []string{"", "911", "call me", "555-0123", "020 7946 0000", "1-900-555-0123", "+1 512 976 1234", "(112) 555-0123", "+0123456789", "+1234567890123456", "sip:dana@example.com", "+1512555O123"} {
		if n, _, err := Number(in); err == nil {
			t.Errorf("%q was read as %s", in, n)
		} else if in != "" && strings.Contains(err.Error(), in) {
			t.Errorf("the error repeats the number: %v", err)
		}
	}
}

func TestNumberNode(t *testing.T) {
	reg := extensions.NewRegistry()
	Contribute(reg)
	for in, want := range map[string][4]string{
		"(512) 555-0123 ext. 4": {"+15125550123", "4", "(512) 555-0123", ""},
		"+44 (0)20 7946 0000":   {"+442079460000", "", "+442079460000", ""},
		"  ":                    {"", "", "", "there is no phone number"},
		"911":                   {"", "", "", "the phone number is not a whole one"},
	} {
		for _, n := range cognition.Nodes.All(reg) {
			if n.ID != NumberNode {
				continue
			}
			out, _, err := n.Run(nil, cognition.Values{"text": in})
			got := [4]string{out["number"].(string), out["extension"].(string), out["shown"].(string), out["problem"].(string)}
			if err != nil || got != want {
				t.Errorf("%q gave %q (%v), want %q", in, got, err, want)
			}
		}
	}
}
