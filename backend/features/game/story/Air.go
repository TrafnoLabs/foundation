package story

import (
	"fmt"
	"math"
	"strings"
)

// Air is the light and weather of an area for a while: between two hours,
// while a condition holds, or always. Of an area's several, the first that
// holds is what is seen there. What an entry leaves out is as it is without
// it.
type Air struct {
	Title    string   `json:"title,omitempty"`                                                                       // what its author calls it, e.g. Morning fog
	From     *float64 `json:"from,omitempty"`                                                                        // the hour it begins, 0 to 24,
	To       *float64 `json:"to,omitempty"`                                                                          // and ends; before from, the next morning
	When     string   `json:"when,omitempty" of:"condition"`                                                         // while this holds
	Light    string   `json:"light,omitempty"`                                                                       // the sun's color, #rrggbb
	Bright   *float64 `json:"bright,omitempty"`                                                                      // how much light there is, 1 as usual
	Sky      string   `json:"sky,omitempty"`                                                                         // the color of the sky and of the fog
	Sight    float64  `json:"sight,omitempty"`                                                                       // metres one sees through fog
	Falls    string   `json:"falls,omitempty" in:"rain snow"`                                                        // what falls,
	Much     *float64 `json:"much,omitempty"`                                                                        // and how much, 0 to 1
	Lies     *float64 `json:"lies,omitempty"`                                                                        // how much snow lies, 0 to 1
	Wind     float64  `json:"wind,omitempty"`                                                                        // metres a second,
	WindFrom string   `json:"windFrom,omitempty" in:"north northeast east southeast south southwest west northwest"` // west without it
}

// MaxAir bounds the entries of an area's air.
const MaxAir = 24

var winds = strings.Fields("north northeast east southeast south southwest west northwest")

// CheckAir says what is wrong with an area's air, or nothing.
func CheckAir(air []Air) string {
	if len(air) > MaxAir {
		return fmt.Sprintf("an area has at most %d entries of light and weather", MaxAir)
	}
	between := func(v *float64, low, high float64) bool {
		return v == nil || !math.IsNaN(*v) && *v >= low && *v <= high
	}
	for i, a := range air {
		what := fmt.Sprintf("air %d", i+1)
		if a.Title != "" {
			what = fmt.Sprintf("%q", a.Title)
		}
		say := func(why string) string { return what + ": " + why }
		switch {
		case len([]rune(a.Title)) > 80:
			return say("its title is at most 80 characters")
		case (a.From == nil) != (a.To == nil):
			return say("it needs the hour it begins and the hour it ends, or neither")
		case !between(a.From, 0, 24) || !between(a.To, 0, 24):
			return say("an hour is from 0 to 24")
		case a.From != nil && *a.From == *a.To:
			return say("it begins and ends at the same hour")
		case a.Light != "" && !colorValue.MatchString(a.Light), a.Sky != "" && !colorValue.MatchString(a.Sky):
			return say("a color is such as #9fb6cf")
		case !between(a.Bright, 0, 3):
			return say("bright is from 0 to 3, 1 as usual")
		case a.Sight != 0 && !between(&a.Sight, 5, 5000):
			return say("one sees from 5 to 5000 metres")
		case a.Falls != "" && a.Falls != "rain" && a.Falls != "snow":
			return say("rain or snow falls")
		case !between(a.Much, 0, 1):
			return say("how much falls is from 0 to 1")
		case a.Much != nil && a.Falls == "":
			return say("say what falls, rain or snow, beside how much")
		case !between(a.Lies, 0, 1):
			return say("how much snow lies is from 0 to 1")
		case !between(&a.Wind, 0, 50):
			return say("the wind is from 0 to 50 metres a second")
		case a.WindFrom != "" && !oneOf(winds, a.WindFrom):
			return say("the wind comes from " + strings.Join(winds, ", "))
		}
		if a.When != "" {
			if _, err := Compile(a.When); err != nil {
				return say(err.Error())
			}
		}
	}
	return ""
}

func oneOf(all []string, v string) bool {
	for _, a := range all {
		if a == v {
			return true
		}
	}
	return false
}
