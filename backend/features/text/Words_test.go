package text

import "testing"

func TestCountWords(t *testing.T) {
	for s, want := range map[string]int{
		"":                               0,
		"   \n\t ":                       0,
		"The harbour was quiet.":         4,
		"She stopped—then ran.":          4,
		"She stopped — then ran.":        4,
		"She stopped--then ran.":         4,
		"She stopped – then ran.":        4,
		"a well-worn, two-moon sky":      4,
		"don't; the sailors’ o'clock":    4,
		"3,000 ships at 10:30 for $4.50": 6,
		"1914–1918 and 1914-1918":        3,
		"Wait...what? Wait…what?":        4,
		"“Yes,” she said. ‘No.’":         4,
		"* * *":                          0,
		"# — …":                          0,
		"e.g. Dr. Wu, Ph.D.":             4,
		"one\ntwo\tthree":                3,
		"naïve café Ærø":                 3,
		"月が二つ":                           4,
		"The word 月 here":                4,
		"non\u00a0breaking":              2,
	} {
		if got := CountWords(s); got != want {
			t.Errorf("%q: %d words, want %d", s, got, want)
		}
	}
}
