package story

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
)

// Where places are from each other, as the books say it (forge 81b-5): two
// days' ride north of the harbour. It is read from the words themselves, by
// a few ways of saying it, so that each has its quote and no model is asked;
// what is said in other ways an author can add to the map.

const typePlace = "place"

const (
	manyWord = `(?:a|an|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|fourteen|fifteen|twenty|thirty|forty|fifty|sixty|a hundred|half an?|\d+(?:\.\d+)?)`
	unitWord = `(?:days?|nights?|hours?|weeks?|months?|miles?|leagues?|kilomet(?:re|er)s?|km)`
	byWord   = `(?:ride|riding|walk|walking|march|marching|journey|travel|sail|sailing|voyage|on foot|on horseback|by ship|by sea|by boat|by road|by horse|by coach|by cart)`
	howFar   = `(` + manyWord + `)[ -](?:(?:full|long|good|hard|short|whole|weary)[ -])?(` + unitWord + `)(?:['’]s?)?(?:[ -](?:(?:hard|steady|slow|easy|good)[ -])?(` + byWord + `))?`
	wayWord  = `(?:due |just |almost |straight |directly )?(?:to the |the )?(north[ -]?east|north[ -]?west|south[ -]?east|south[ -]?west|north|south|east|west)(?:ern|wards?)?`
	// a place, once each name in a sentence is put as its number
	placeWord = `\x01(\d+)\x02`
	liesWord  = `(?:is|was|lay|lies|stood|stands|sat|sits|rose|rises|had lain|had stood|had been|has always been|had always been|crouched|perched)`
	nearWord  = `(?:near|beside|close to|next to|close by|hard by|just outside|within sight of|in sight of|a stone['’]s throw from|not far from|in the shadow of)`
)

var (
	// speaksOfWay picks the sentences worth a closer look, whatever the
	// places are called
	speaksOfWay = regexp.MustCompile(`(?i)\b(?:north|south|east|west|north[ -]?(?:east|west)|south[ -]?(?:east|west)|` + unitWord + `|near|beside|close to|next to|close by|hard by|just outside|sight of|stone['’]s throw|not far from|in the shadow of|(?:could|can) (?:just )?see)\b`)
	// unsaid takes back what its part of the sentence says
	unsaid = regexp.MustCompile(`(?i)\b(?:not|never|if|no longer|as though|as if)\b|n['’]t\b`)

	// Tolland, two days' ride north of the harbour; Tolland lay north of it
	liesOff  = regexp.MustCompile(`(?i)` + placeWord + `(?:,|\s+` + liesWord + `\b)[^\x01]{0,40}?(?:\b` + howFar + `\s+)?(?:away\s+)?(?:\b` + wayWord + `\s+)?(?:\b(?:of|from|beyond))\s+(?:the\s+)?` + placeWord)
	liesNear = regexp.MustCompile(`(?i)` + placeWord + `(?:,|\s+` + liesWord + `\b)[^\x01]{0,30}?\b` + nearWord + `\s+(?:the\s+)?` + placeWord)
	// Two days' ride north of the harbour lay Tolland
	offLies  = regexp.MustCompile(`(?i)(?:\b` + howFar + `\s+)?(?:away\s+)?(?:\b` + wayWord + `\s+)?\b(?:of|from|beyond)\s+(?:the\s+)?` + placeWord + `,?\s+` + liesWord + `\s+(?:the\s+)?` + placeWord)
	nearLies = regexp.MustCompile(`(?i)\b` + nearWord + `\s+(?:the\s+)?` + placeWord + `,?\s+` + liesWord + `\s+(?:the\s+)?` + placeWord)
	fromTo   = regexp.MustCompile(`(?i)(?:\b` + wayWord + `\s+)?\bfrom\s+(?:the\s+)?` + placeWord + `(?:\s+` + wayWord + `)?\s+to\s+(?:the\s+)?` + placeWord)
	between  = regexp.MustCompile(`(?i)\bbetween\s+(?:the\s+)?` + placeWord + `\s+and\s+(?:the\s+)?` + placeWord)
	seenFrom = regexp.MustCompile(`(?i)\bfrom\s+(?:the\s+)?` + placeWord + `[^\x01]{0,60}\b(?:could|can)\s+(?:just\s+)?see\s+(?:the\s+)?` + placeWord)
	seeFrom  = regexp.MustCompile(`(?i)\b(?:could|can)\s+(?:just\s+)?see\s+(?:the\s+)?` + placeWord + `[^\x01]{0,40}\bfrom\s+(?:the\s+)?` + placeWord)
	farHow   = regexp.MustCompile(`(?i)\b` + howFar)
)

// Said is a bearing with the words it was read in.
type Said struct {
	worldmap.Bearing
	Quote string
	Scene int // -1 for a fact with no scene of its own
	Count int // how many sentences say so
}

// placeNames finds the names of a story's places in a text.
type placeNames struct {
	find *regexp.Regexp
	of   map[string]string // the entry, by its name in small letters
}

func (s *Story) placeNames() placeNames {
	p := placeNames{of: map[string]string{}}
	var names []string
	for _, e := range s.View.Entries {
		if e.Proposed || e.Type != typePlace {
			continue
		}
		for _, n := range e.Names {
			n = strings.TrimSpace(n)
			short := n
			if low := strings.ToLower(n); strings.HasPrefix(low, "the ") {
				short = n[4:]
			}
			low := strings.ToLower(short)
			if short == "" || p.of[low] != "" {
				continue
			}
			p.of[low] = e.ID
			q := strings.ReplaceAll(regexp.QuoteMeta(short), "'", "['’]")
			if nameless(n) {
				// the harbour, not a harbour nor any harbour's
				q = `(?i:the ` + q + `)`
			}
			names = append(names, q)
		}
	}
	if len(names) == 0 {
		return p
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	p.find = regexp.MustCompile(`(?:^|[^\p{L}])(` + strings.Join(names, "|") + `)(?:$|[^\p{L}])`)
	return p
}

// number puts a number in the place of each name, and gives whose they are.
func (p placeNames) number(text, here string) (string, []string) {
	var out strings.Builder
	var who []string
	put := func(id string) {
		out.WriteString("\x01" + strconv.Itoa(len(who)) + "\x02")
		who = append(who, id)
	}
	for text != "" {
		m := p.find.FindStringSubmatchIndex(text)
		if m == nil {
			break
		}
		name := strings.ToLower(strings.ReplaceAll(text[m[2]:m[3]], "’", "'"))
		out.WriteString(text[:m[2]])
		id := p.of[name]
		if id == "" {
			id = p.of[strings.TrimPrefix(name, "the ")]
		}
		put(id)
		text = text[m[3]:]
	}
	out.WriteString(text)
	if here != "" { // two days north of here
		if at := regexp.MustCompile(`(?i)\b(?:of|from) here\b`).FindStringIndex(out.String()); at != nil {
			whole := out.String()
			out.Reset()
			out.WriteString(whole[:at[1]-4])
			put(here)
			out.WriteString(whole[at[1]:])
		}
	}
	return out.String(), who
}

// where reads the bearings in one sentence.
func (p placeNames) where(sentence, here string) []worldmap.Bearing {
	if p.find == nil || !speaksOfWay.MatchString(sentence) || strings.Contains(sentence, "?") {
		return nil
	}
	text, who := p.number(sentence, here)
	if len(who) < 2 {
		return nil
	}
	var out []worldmap.Bearing
	add := func(of, from, way string, far []string, near bool) {
		a, _ := strconv.Atoi(of)
		b, _ := strconv.Atoi(from)
		x := worldmap.Bearing{Of: who[a], From: who[b], Way: wayOf(way), Near: near}
		if len(far) == 3 && far[0] != "" {
			x.Days, x.Km, x.By = amount(far[0], far[1], far[2])
		}
		if x.Of == x.From || x.Way == "" && x.Days == 0 && x.Km == 0 && !x.Near ||
			slices.ContainsFunc(out, func(o worldmap.Bearing) bool { return o.Of == x.Of && o.From == x.From }) {
			return
		}
		out = append(out, x)
	}
	// each gives what a way of saying it finds, but for what its own part of
	// the sentence denies or supposes: a man who had never been there still
	// says where it is
	each := func(way *regexp.Regexp, do func(g []string, before string)) {
		for _, m := range way.FindAllStringSubmatchIndex(text, -1) {
			part := text[strings.LastIndexAny(text[:m[0]], ",;:“\"")+1 : m[1]]
			if !unsaid.MatchString(strings.ReplaceAll(strings.ToLower(part), "not far from", "")) {
				do(groups(text, m), text[:m[0]])
			}
		}
	}
	each(liesOff, func(m []string, _ string) {
		if !strings.Contains(strings.ToLower(m[0]), "in the "+strings.ToLower(m[5])) || m[5] == "" {
			add(m[1], m[6], m[5], m[2:5], false)
		}
	})
	each(offLies, func(m []string, before string) {
		if !strings.HasSuffix(strings.ToLower(before), "in the ") {
			add(m[6], m[5], m[4], m[1:4], false)
		}
	})
	// How long it takes from one place to another may stand anywhere in the
	// sentence, when it is the only one there
	var far []string
	if all := farHow.FindAllStringSubmatch(text, -1); len(all) == 1 {
		far = all[0][1:4]
	}
	each(fromTo, func(m []string, _ string) { add(m[4], m[2], cmp.Or(m[1], m[3]), far, false) })
	each(between, func(m []string, _ string) { add(m[2], m[1], "", far, false) })
	each(liesNear, func(m []string, _ string) { add(m[1], m[2], "", nil, true) })
	each(nearLies, func(m []string, _ string) { add(m[2], m[1], "", nil, true) })
	each(seenFrom, func(m []string, _ string) { add(m[2], m[1], "", nil, true) })
	each(seeFrom, func(m []string, _ string) { add(m[1], m[2], "", nil, true) })
	return out
}

func groups(text string, m []int) []string {
	out := make([]string, len(m)/2)
	for i := range out {
		if m[2*i] >= 0 {
			out[i] = text[m[2*i]:m[2*i+1]]
		}
	}
	return out
}

func wayOf(said string) string {
	said = strings.ToLower(said)
	out := ""
	for _, w := range []string{"north", "south", "east", "west"} {
		if strings.Contains(said, w) {
			out += w[:1]
		}
	}
	return out
}

var manyWords = map[string]float64{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"eleven": 11, "twelve": 12, "fourteen": 14, "fifteen": 15, "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "a hundred": 100, "half a": 0.5, "half an": 0.5}

// Hours travelled in a day, on land and at sea.
const (
	landHours = 10
	seaHours  = 24
)

// amount is a distance in words as days of a journey, or km.
func amount(many, unit, by string) (days, km float64, how string) {
	n, known := manyWords[strings.ToLower(many)]
	if !known {
		n, _ = strconv.ParseFloat(many, 64)
	}
	switch by = strings.ToLower(by); {
	case strings.HasPrefix(by, "rid") || strings.Contains(by, "horse") || by == "by coach":
		how = worldmap.Horse
	case strings.HasPrefix(by, "walk") || strings.HasPrefix(by, "march") || by == "on foot":
		how = worldmap.Foot
	case strings.HasPrefix(by, "sail") || by == "voyage" || by == "by ship" || by == "by sea" || by == "by boat":
		how = worldmap.Ship
	}
	switch unit = strings.ToLower(unit); {
	case strings.HasPrefix(unit, "day"), strings.HasPrefix(unit, "night"):
		return n, 0, how
	case strings.HasPrefix(unit, "hour"):
		if how == worldmap.Ship {
			return n / seaHours, 0, how
		}
		return n / landHours, 0, how
	case strings.HasPrefix(unit, "week"):
		return n * 7, 0, how
	case strings.HasPrefix(unit, "month"):
		return n * 30, 0, how
	case strings.HasPrefix(unit, "mile"):
		return 0, n * 1.609, ""
	case strings.HasPrefix(unit, "league"):
		return 0, n * 4.83, ""
	}
	return 0, n, ""
}

// Bearings are where the books say places are from each other: what settled
// books say first, then in the order they are read, each said once.
func (s *Story) Bearings() []Said {
	names := s.placeNames()
	if names.find == nil {
		return []Said{}
	}
	out := []Said{}
	at := map[string]int{}
	add := func(b worldmap.Bearing, quote string, scene int) {
		b.Key = "where:" + hashOf(strings.Join([]string{b.Of, b.From, b.Way, strconv.FormatFloat(b.Days, 'g', 4, 64), strconv.FormatFloat(b.Km, 'g', 4, 64), b.By, strconv.FormatBool(b.Near)}, "|"))[:12]
		if i, is := at[b.Key]; is {
			out[i].Count++
			return
		}
		at[b.Key] = len(out)
		out = append(out, Said{Bearing: b, Quote: cut(quote, maxQuote), Scene: scene, Count: 1})
	}
	for _, settled := range []bool{true, false} {
		for i, sc := range s.Scenes {
			if s.Books[sc.Book].Settled != settled {
				continue
			}
			for _, line := range sc.text.ways {
				for _, b := range names.where(line, sc.Place) {
					add(b, line, i)
				}
			}
			// What a check noted says the same in plainer words
			if sc.Check == nil {
				continue
			}
			for _, f := range sc.Check.Facts {
				if f.State == Struck || !speaksOfWay.MatchString(f.Said()) {
					continue
				}
				for _, b := range names.where(f.Said(), sc.Place) {
					add(b, cmp.Or(f.Quote, f.Said()), i)
				}
			}
		}
	}
	return out
}

// ways are the sentences of a text that may say where a place is.
func ways(plain string) []string {
	var out []string
	for _, line := range strings.Split(plain, "\n") {
		if !speaksOfWay.MatchString(line) {
			continue
		}
		for _, t := range sentences(line) {
			if speaksOfWay.MatchString(t) {
				out = append(out, t)
			}
		}
	}
	return out
}
