package listing

import "regexp"

// claim is something a buyer relies on, and what else tells it.
type claim struct {
	kind string
	is   *regexp.Regexp
	// from are other words that say as much: oak says wood
	from []*regexp.Regexp
	// denies says that its opposite is a claim of its own: not for the
	// dishwasher must be told as for the dishwasher must
	denies bool
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)\b(?:` + s + `)\b`) }

func said(kind string, is string, from ...string) claim {
	c := claim{kind: kind, is: re(is), denies: kind == "care" || kind == "safety"}
	for _, f := range from {
		c.from = append(c.from, re(f))
	}
	return c
}

// of is a word that is a material only where it is used as one: a picture of
// a pine forest is not made of pine.
func of(name string, from ...string) claim {
	return said("material", `(?:made (?:of|from|in|with)|solid|reclaimed|genuine|real|(?:carved|cut|turned) (?:from|in|out of))(?: \w+){0,2} `+name+`|`+name+`[- ](?:wood|board|frame|handle|veneer|base|plated|filled|vermeil|wire|chain)`, append(from, name)...)
}

var claims = []claim{
	said("care", `dish[- ]?washer(?:[- ]?(?:safe|proof|friendly))?`),
	said("care", `micro[- ]?wav(?:e|es|ed|able|eable)(?:[- ]?safe)?`),
	said("care", `oven[- ]?(?:safe|proof)|(?:in|for) the oven`, `oven`),
	said("care", `freezer(?:[- ]?safe)?`),
	said("care", `machine[- ]?wash(?:able|ed|ing)?|washing machine`),
	said("care", `tumble[- ]?dr(?:y|ied|ying)`, `dryer`),
	said("care", `hand[- ]?wash(?:ing|ed)?(?: only)?|wash(?:ed)? by hand`),
	said("care", `dry[- ]?clean(?:ed|ing)?(?: only)?`),
	said("care", `wipes? clean|easy to clean|easy[- ]care|stain[- ]?(?:resistant|proof)`),

	said("safety", `food[- ]?(?:safe|grade)|safe for food`),
	said("safety", `non[- ]?toxic|toxin[- ]free|chemical[- ]free`),
	said("safety", `(?:lead|nickel|bpa|latex|phthalate|gluten|nut|allergen)[- ]free`),
	said("safety", `hypo[- ]?allergenic|(?:for|on) sensitive skin`),
	said("safety", `(?:child|baby|kid|toddler|pet)[- ]?(?:safe|proof)|safe for (?:babies|baby|kids|children|toddlers|pets|cats|dogs)`),
	said("safety", `water[- ]?(?:proof|resistant)|weather[- ]?(?:proof|resistant)`),
	said("safety", `(?:heat|fire|flame|scratch|shatter)[- ]?(?:proof|resistant|retardant)|unbreakable`),
	said("safety", `(?:heals?|cures?|relieves?|treats?|eases?|reduces?)(?: \w+){0,2} (?:pain|anxiety|stress|inflammation|insomnia|headaches?|arthritis|eczema)`),

	said("origin", `hand[- ]?(?:made|crafted|thrown|painted|drawn|sewn|stitched|woven|knit(?:ted)?|carved|poured|printed|dyed|built|cut|finished|bound|forged|blown)|(?:made|painted|sewn|carved|drawn|knitted|thrown|woven) by hand`,
		`by hand|hand[- ]?\w+(?:ed|en|wn)`, `I(?:'ve| have)?(?: just| also)? (?:made|make|knit|knitted|paint|painted|sew|sewed|sewn|carve|carved|threw|throw|draw|drew|drawn|crochet|crocheted|pour|poured|built|build|weave|wove|forge|print|printed|bake|baked)`),
	said("origin", `locally (?:made|sourced|grown)|(?:small|family)[- ]?(?:batch|run|farm)(?:es)?`, `local(?:ly)?`),
	said("origin", `vintage|antique|retro original`),
	said("origin", `one[- ]of[- ]a[- ]kind|limited edition|signed and numbered|only \d+ (?:made|left)`, `only one|one[- ]off|limited`),
	said("origin", `made to order|custom[- ]made|made just for you`, `made to order|to order|custom`),

	said("promise", `organic(?:ally)?`),
	said("promise", `eco[- ]?(?:friendly|conscious)|sustainabl[ey]|sustainability|environmentally friendly|carbon[- ]neutral|planet[- ]friendly`),
	said("promise", `recycled|up[- ]?cycled|re[- ]?purposed`),
	said("promise", `biodegradable|compostable|plastic[- ]free`),
	said("promise", `fair[- ]?trade|ethically (?:made|sourced)`),
	said("promise", `cruelty[- ]free|vegan`),
	said("promise", `certified|patented|licensed|officially?|award[- ]winning|best[- ]?sell(?:er|ing)|as seen (?:in|on)`),
	said("promise", `guarantee[ds]?|warranty|money[- ]back|lifetime`),
	said("promise", `free (?:shipping|postage|delivery|returns)|ships? (?:in|within|the same|same|next)|(?:same|next)[- ]day`, `free (?:shipping|postage|delivery|returns)|ships?|post(?:ed)? (?:in|within)`),
	said("promise", `archival|museum[- ]quality|acid[- ]free|fade[- ](?:resistant|proof)|light[- ]?fast|heirloom`),
	said("promise", `perfect(?:ly)? (?:safe|for (?:babies|newborns|allergies))|will last (?:a|for)(?: \w+){1,2}`),

	said("material", `gicl[eé]e`),
	said("material", `ceramics?`, `stoneware|porcelain|earthenware|clay|pottery|potter`),
	said("material", `stoneware`), said("material", `porcelain|bone china`), said("material", `earthenware|terracotta`),
	said("material", `cotton`), said("material", `linen`), said("material", `wool(?:len|en)?`, `merino|alpaca|cashmere|lambswool`),
	said("material", `merino`), said("material", `alpaca`), said("material", `cashmere`), said("material", `silk`), said("material", `velvet`),
	said("material", `leather`, `suede|cowhide`), said("material", `suede`), said("material", `denim`), said("material", `canvas`), said("material", `polyester|nylon|spandex|elastane`),
	said("material", `resin|epoxy`), said("material", `beeswax`), said("material", `soy(?: wax)?|soya`), said("material", `paraffin`), said("material", `essential oils?`),
	said("material", `sterling(?: silver)?`, `925`), said("material", `(?:9|10|14|18|22|24) ?(?:k|kt|ct|karat|carat)(?: \w+)? ?gold`),
	said("material", `stainless(?: steel)?`), said("material", `gemstones?|diamonds?|sapphires?|emeralds?|rub(?:y|ies)`),
	said("material", `wooden|(?:made of|solid|real) wood`, `wood|oak|walnut|pine|maple|cherry|birch|beech|ash|cedar|teak|olivewood|bamboo|plywood`),
	of("oak"), of("walnut"), of("pine"), of("maple"), of("cherry"), of("birch"), of("beech"), of("ash"), of("cedar"), of("teak"), of("bamboo"), of("mahogany"), of("olive"),
	of("gold"), of("silver", `sterling`), of("brass"), of("copper"), of("bronze"), of("pewter"), of("steel", `stainless`), of("iron"), of("aluminum", `aluminium`),
	of("glass"), of("marble"), of("stone"), of("slate"), of("shell"), of("bone"), of("horn"), of("feathers?"), of("concrete"), of("plastic", `acrylic|pvc|vinyl`),
}
