package voice

import (
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

var (
	extension = regexp.MustCompile(`(?i)\s*(?:,|;ext=|ext\.?|extension|x|#)\s*(\d{1,8})\s*$`)
	written   = regexp.MustCompile(`^\+?[\d\s().\-/\x{00a0}]+$`)
	digits    = regexp.MustCompile(`\D`)
	northAm   = regexp.MustCompile(`^1[2-9]\d{2}[2-9]\d{6}$`)
	premium   = regexp.MustCompile(`^1(?:900\d{7}|\d{3}976\d{4})$`)
)

// Number reads a phone number as people write it and gives it in E.164
// (+15125550123), with the extension apart, which a person dials once the
// call is answered. A number without a country is taken as a North
// American one of ten digits; any other needs its + and country. Numbers
// that bill the caller extra (1-900, 976) are refused, and so is anything
// too short to be a whole number, such as 911. An error never repeats the
// number, since errors are logged.
func Number(s string) (number, ext string, err error) {
	bad := func(why string) (string, string, error) {
		return "", "", connectors.Errorf(connectors.CodeInvalid, "the phone number %s", why)
	}
	t := strings.TrimSpace(s)
	if len(t) > 4 && strings.EqualFold(t[:4], "tel:") {
		t = t[4:]
	}
	if m := extension.FindStringSubmatchIndex(t); m != nil {
		ext, t = t[m[2]:m[3]], t[:m[0]]
	}
	if !written.MatchString(t) {
		return bad("cannot be read")
	}
	d := digits.ReplaceAllString(t, "")
	switch {
	case strings.HasPrefix(t, "+"):
		// People write a national 0 in brackets: +44 (0)20 7946 0000
		if strings.Contains(t, "(0)") {
			d = digits.ReplaceAllString(strings.Replace(t, "(0)", "", 1), "")
		}
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case len(d) == 10:
		d = "1" + d
	case len(d) == 11 && d[0] == '1':
	case len(d) < 7:
		return bad("is not a whole one")
	default:
		return bad("needs its country, such as +44 20 7946 0000")
	}
	if len(d) < 8 || len(d) > 15 || d[0] == '0' {
		return bad("is not a whole one")
	}
	if premium.MatchString(d) {
		return bad("is one that bills the caller extra, which is never called")
	}
	if d[0] == '1' && !northAm.MatchString(d) {
		return bad("is not a North American one")
	}
	return "+" + d, ext, nil
}
