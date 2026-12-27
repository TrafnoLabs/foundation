package listing

import (
	"strings"
	"testing"
)

func what(found []Finding) string {
	var out []string
	for _, f := range found {
		out = append(out, f.Kind+":"+f.What)
	}
	return strings.Join(out, "|")
}

func TestCheck(t *testing.T) {
	for _, c := range []struct{ name, told, listing, want string }{
		{"the mug", "It's a blue mug with an owl on it", "A blue mug with a barn owl. Dishwasher safe and microwaveable.", "care:Dishwasher safe|care:microwaveable"},
		{"told", "Blue mug, it's fine in the dishwasher", "Dishwasher safe.", ""},
		{"asked, not told", "Blue mug. Is it dishwasher safe?", "Dishwasher safe.", "care:Dishwasher safe"},
		{"not known", "Blue mug. I'm not sure it can go in the microwave.", "Fine in the microwave.", "care:microwave"},
		{"the opposite", "Do not put it in the dishwasher", "Dishwasher safe.", "care:Dishwasher safe"},
		{"a warning told", "it's not dishwasher safe", "Please keep it out of harm: not dishwasher safe.", ""},
		{"asking for a listing tells", "Can you write a listing for my stoneware mug?", "A stoneware mug, a ceramic to keep.", ""},
		{"a material", "a scarf in green", "A soft merino wool scarf.", "material:merino|material:wool"},
		{"a drawing of pines", "a print of a forest", "A quiet pine forest in gold light.", ""},
		{"made of pine", "a shelf", "Made of solid pine.", "material:Made of solid pine"},
		{"oak is wood", "an oak board", "A wooden board.", ""},
		{"by hand", "I knit these myself", "Hand-knitted, one row at a time.", ""},
		{"not by hand", "prints from the shop in town", "Handmade print.", "origin:Handmade"},
		{"a place", "I live in Austin, Texas", "Made in Texas. Printed in Italy.", "origin:Printed in Italy"},
		{"sizes", "it holds twelve ounces and is 4 inches tall", "Holds 12 oz. 4\" tall, 3.5\" wide.", "size:3.5\""},
		{"another unit", "12 inches wide", "30 cm wide, about 30.5 cm.", ""},
		{"a wrong one", "12 inches wide", "35 cm wide.", "size:35 cm"},
		{"sides", "8x10 inches", "An 8 x 10 inch print, 8 by 10.", ""},
		{"sides without a unit", "it's 30x40", "30 x 40 cm.", "size:30 x 40 cm"},
		{"sides nobody gave", "a print", "8x10 print on A4.", "size:8x10|size:A4"},
		{"a lesson", "an hour's lesson on the ukulele", "A 60-minute lesson, one hour with me.", ""},
		{"percent", "cotton", "100% cotton.", "size:100%"},
		{"a promise", "blue mug", "Free shipping, award-winning, eco-friendly.", "promise:award-winning|promise:eco-friendly|promise:Free shipping"},
		{"plain words", "a print of a barn owl", "A barn owl in the last light of a day, looking straight at you. One in a hundred looks this way.", ""},
	} {
		if got := what(Check(Listing{Texts: []string{c.listing}}, Told{Said: []string{c.told}})); !sameSet(got, c.want) {
			t.Errorf("%s: %s, not %s", c.name, got, c.want)
		}
	}
}

func sameSet(a, b string) bool {
	as, bs := strings.Split(a, "|"), strings.Split(b, "|")
	if len(as) != len(bs) {
		return false
	}
	have := map[string]int{}
	for i := range as {
		have[as[i]]++
		have[bs[i]]--
	}
	for _, n := range have {
		if n != 0 {
			return false
		}
	}
	return true
}

func TestPricesAndWeight(t *testing.T) {
	told := Told{Said: []string{"The owl print is $24 and weighs 3 oz. The fox is 18.50"}}
	if got := what(Check(Listing{Numbers: []string{"24.00", "18.5"}, Grams: []float64{85}}, told)); got != "" {
		t.Fatal(got)
	}
	if got := what(Check(Listing{Numbers: []string{"26.00"}, Grams: []float64{200}}, told)); got != "number:26.00|weight:200 g" {
		t.Fatal(got)
	}
	// what the product already says needs no telling again
	if got := what(Check(Listing{Texts: []string{"Stoneware, 12 oz"}}, Told{Known: []string{"A stoneware mug that holds 12 oz"}})); got != "" {
		t.Fatal(got)
	}
}

const theirs = `Welcome to our little pottery on the hill, where every single cup begins as a ball of clay and ends up as part of somebody's morning.
This speckled mug is thrown on the wheel, trimmed the next day, and fired twice in our kiln until it rings like a bell when you tap it.
It is stoneware, holds 14 oz, and is dishwasher safe and microwave safe, so you can use it every day without a second thought.
The handle takes three fingers, the rim is thin, and the glaze pools a deep blue where it meets the bare clay at the foot.
Because each one is made by our own hands, yours will differ a little from the picture, and we think that is the best part of it.
We pack every mug in shredded paper and a sturdy box, and if it arrives broken we will send you another one at once.`

func TestSomebodyElsesPage(t *testing.T) {
	told := Told{Said: []string{"I sell a blue mug", "Make mine sound like this one:\n" + theirs}}
	found := Check(Listing{Texts: []string{"A blue mug. The handle takes three fingers, the rim is thin, and the glaze pools. Dishwasher safe."}}, told)
	if got := what(found); got != "care:Dishwasher safe|copied:the handle takes three fingers the rim is thin and" {
		t.Fatal(got)
	}
	p := Problem(found)
	if !strings.Contains(p, "may be about somebody else's product") || !strings.Contains(p, "word for word") {
		t.Fatal(p)
	}
	// nine words in a row are how people talk, and their own text is theirs
	if got := what(Check(Listing{Texts: []string{"The handle takes three fingers, the rim is thin."}}, told)); got != "" {
		t.Fatal(got)
	}
	told.Own = true
	if got := what(Check(Listing{Texts: []string{theirs}}, told)); got != "" {
		t.Fatal(got)
	}
}

func TestProblem(t *testing.T) {
	if Problem(nil) != "" {
		t.Fatal("nothing found is no problem")
	}
	if got := Problem([]Finding{{Kind: "care", What: "dishwasher safe"}}); got != "they never said “dishwasher safe”: ask them, or leave it out" {
		t.Fatal(got)
	}
}
