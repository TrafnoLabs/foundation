package voice

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	_ "time/tzdata" // every process knows the same zones
)

// zones.txt is libphonenumber's table of the time zones a number's first
// digits are used in (Apache 2.0, its notice is kept in the file), without
// the line for all of North America, which says nothing.
//
//go:embed zones.txt
var zonesText string

var zones = sync.OnceValue(func() map[string][]string {
	m := map[string][]string{}
	for l := range strings.Lines(zonesText) {
		if prefix, list, ok := strings.Cut(strings.TrimSpace(l), "|"); ok {
			m[prefix] = strings.Split(list, "&")
			if len(prefix) > 4 && prefix[0] == '1' { // a North American area that is split: all of its zones
				a := "area" + prefix[:4]
				for _, z := range m[prefix] {
					if !slices.Contains(m[a], z) {
						m[a] = append(m[a], z)
					}
				}
			}
		}
	}
	return m
})

// Zones are the time zones an E.164 number's area is in, sorted; none when
// its digits do not say, as those of a toll-free number, or of an area code
// newer than the table. A mobile number may have moved away from its area.
func Zones(e164 string) []string {
	d := strings.TrimPrefix(e164, "+")
	for n := min(len(d), 9); n > 0; n-- {
		if z, ok := zones()[d[:n]]; ok {
			z = slices.Clone(z)
			slices.Sort(z)
			return z
		}
	}
	if len(d) > 4 && d[0] == '1' {
		z := slices.Clone(zones()["area"+d[:4]])
		slices.Sort(z)
		return z
	}
	return nil
}
