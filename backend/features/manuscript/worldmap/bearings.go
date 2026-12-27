package worldmap

import (
	"math"
	"slices"
)

// Ways to travel.
const (
	Foot  = "foot"
	Horse = "horse"
	Ship  = "ship"
)

// Bearing is where a place is from another: two days' ride north of it. The
// text gives most of them, and the author their own.
type Bearing struct {
	Key  string  `json:"key"`
	Own  bool    `json:"own"`
	Of   string  `json:"of"`   // the place it tells of
	From string  `json:"from"` // the place it is told from
	Way  string  `json:"way"`  // n, ne, e, se, s, sw, w or nw; empty when nothing says
	Days float64 `json:"days"` // a journey's length; 0 when nothing says
	By   string  `json:"by"`   // how it is travelled; empty when nothing says
	Km   float64 `json:"km"`   // how far; 0 when nothing says
	Near bool    `json:"near"` // beside it, or in sight of it
}

// Ways are the directions, clockwise from the north.
var Ways = []string{"n", "ne", "e", "se", "s", "sw", "w", "nw"}

func (b Bearing) check() string {
	switch {
	case b.Of == "" || b.From == "" || b.Of == b.From:
		return "a bearing is from one place to another"
	case b.Way != "" && !slices.Contains(Ways, b.Way):
		return "there is no such direction"
	case b.By != "" && !slices.Contains([]string{Foot, Horse, Ship}, b.By):
		return "there is no such way to travel"
	case b.Days < 0 || b.Days > 10_000 || b.Km < 0 || b.Km > 1_000_000:
		return "that is too far"
	case b.Way == "" && b.Days == 0 && b.Km == 0 && !b.Near:
		return "say in which direction it is, how far, or that it is near"
	}
	return ""
}

func (s Speeds) of(by string) float64 {
	switch by {
	case Foot:
		return s.Foot
	case Ship:
		return s.Ship
	}
	return s.Horse
}

// winding is how much longer a road is than a straight line, about.
const winding = 1.25

// nearKm is how far near is at most.
const nearKm = 40

// slack is how far off, in degrees, a place may be from the way it is said
// to be in: north is anywhere from north-west to north-east.
const slack = 50

// straight is about how far apart in a straight line a bearing says two
// places are, in km; 0 when it does not say.
func (b Bearing) straight(s Speeds) float64 {
	switch {
	case b.Km > 0:
		return b.Km / 1.1
	case b.Days > 0:
		return b.Days * s.of(b.By) / winding
	}
	return 0
}

// off is how many degrees a direction differs from the one said.
func (b Bearing) off(from, of Point) float64 {
	way := float64(slices.Index(Ways, b.Way)) * 45
	is := math.Atan2(of[0]-from[0], from[1]-of[1]) * 180 / math.Pi // north is up
	d := math.Abs(math.Mod(is-way+720, 360))
	return min(d, 360-d)
}

// Way is the direction one point is in from another.
func Way(from, of Point) string {
	is := math.Atan2(of[0]-from[0], from[1]-of[1]) * 180 / math.Pi
	return Ways[int(math.Round(is/45)+8)%8]
}

// Clash is a bearing that cannot be true beside others.
type Clash struct {
	Key  string
	With []string // the fewest others that rule it out
}

// Clashes finds which of a list of bearings no map can keep to: each beside
// those before it that rule it out, so what comes first is what is believed.
func Clashes(list []Bearing, s Speeds) []Clash {
	var out []Clash
	var held []Bearing
	for _, b := range list {
		if with := against(b, held, s); with != nil {
			out = append(out, Clash{Key: b.Key, With: with})
			continue
		}
		held = append(held, b)
	}
	return out
}

func against(b Bearing, held []Bearing, s Speeds) []string {
	way := slices.Index(Ways, b.Way)
	for _, h := range held { // of the same two places
		if way < 0 || h.Way == "" || !(h.Of == b.Of && h.From == b.From || h.Of == b.From && h.From == b.Of) {
			continue
		}
		other := slices.Index(Ways, h.Way)
		if h.Of != b.Of {
			other = (other + 4) % 8
		}
		apart := (way - other + 8) % 8
		if min(apart, 8-apart)*45 > 2*slack {
			return []string{h.Key}
		}
	}
	type step struct {
		to, key string
		km      float64
	}
	// Going north and north again never comes back to where it began
	if way >= 0 {
		next := map[string][]step{}
		for _, h := range held {
			if h.Way == "" {
				continue
			}
			switch (slices.Index(Ways, h.Way) - way + 8) % 8 {
			case 0:
				next[h.From] = append(next[h.From], step{to: h.Of, key: h.Key})
			case 4:
				next[h.Of] = append(next[h.Of], step{to: h.From, key: h.Key})
			}
		}
		came := map[string]step{b.Of: {}}
		for line := []string{b.Of}; len(line) > 0; line = line[1:] {
			for _, n := range next[line[0]] {
				if _, been := came[n.to]; been {
					continue
				}
				came[n.to] = step{to: line[0], key: n.key}
				line = append(line, n.to)
			}
		}
		if _, back := came[b.From]; back {
			var with []string
			for at := b.From; at != b.Of; at = came[at].to {
				with = append(with, came[at].key)
			}
			slices.Reverse(with)
			return with
		}
	}
	// No further apart than the way round by others, and no nearer
	most := func(x Bearing) float64 {
		km := x.straight(s) * 1.5
		if x.Near && (km == 0 || km > nearKm) {
			km = nearKm
		}
		return km
	}
	round := func(from, to string, use []Bearing) (float64, []string) {
		far, came, done := map[string]float64{from: 0}, map[string]step{}, map[string]bool{}
		for {
			here, found := "", false
			for p, d := range far {
				if !done[p] && (!found || d < far[here] || d == far[here] && p < here) {
					here, found = p, true
				}
			}
			if !found {
				return 0, nil
			}
			if done[here] = true; here == to {
				var with []string
				for at := to; at != from; at = came[at].to {
					with = append(with, came[at].key)
				}
				slices.Reverse(with)
				return far[to], with
			}
			for _, h := range use {
				km := most(h)
				there := h.Of
				if h.Of == here {
					there = h.From
				} else if h.From != here {
					continue
				}
				if km == 0 || there == here {
					continue
				}
				if had, is := far[there]; !is || far[here]+km < had {
					far[there] = far[here] + km
					came[there] = step{to: here, key: h.Key}
				}
			}
		}
	}
	const least = 0.6 // a day's journey may be over hills
	if km := b.straight(s) * least; km > 0 {
		if d, with := round(b.From, b.Of, held); with != nil && d < km {
			return with
		}
	}
	if most(b) > 0 { // or it makes one before it too far
		for _, h := range held {
			if km := h.straight(s) * least; km > 0 {
				others := []Bearing{b}
				for _, o := range held {
					if o.Key != h.Key {
						others = append(others, o)
					}
				}
				if d, with := round(h.From, h.Of, others); with != nil && d < km && slices.Contains(with, b.Key) {
					return append([]string{h.Key}, slices.DeleteFunc(with, func(k string) bool { return k == b.Key })...)
				}
			}
		}
	}
	return nil
}
