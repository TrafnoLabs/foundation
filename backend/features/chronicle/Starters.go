package chronicle

import (
	"slices"

	"github.com/SgtFlame/foundation/backend/features/records"
)

// Starter is a set of entry types a writer mode offers (forge 35f-6),
// which a project copies and then edits as its own: a story bible for any
// genre, those of a mystery, a romance and a historical novel with what
// each adds, the fantasy one, and the sci-fi one with technology and
// physical rules.
type Starter struct {
	ID          string
	Title       string
	Description string
	Types       []EntryType
}

func text(name, description string) records.Field {
	return records.Field{Name: name, Type: "text", Description: description}
}

func longText(name, description string) records.Field {
	return records.Field{Name: name, Type: "longText", Description: description}
}

func entryRef(name, description string, many bool) records.Field {
	return records.Field{Name: name, Type: "relation", Description: description, Relation: &records.Relation{Entity: EntryRelation, Many: many}}
}

func choice(name, description string, options ...string) records.Field {
	f := records.Field{Name: name, Type: "enum", Description: description}
	for _, o := range options {
		f.Options = append(f.Options, records.Option{ID: fieldID(o), Name: o})
	}
	return f
}

func several(name, description string, options ...string) records.Field {
	f := choice(name, description, options...)
	f.Type = "multiEnum"
	return f
}

// TypeWorldRule is the entry type of a world's rules (forge 81b-1).
const TypeWorldRule = "worldRule"

// TypeWorldMap is the entry type of the maps of a story's world (forge
// 394g-1). Story Desk writes these entries from its maps, so that search and
// a model find in words what a map shows; nobody writes one by hand.
const TypeWorldMap = "worldMap"

// WorldMap is its definition, given to a project with its first map.
var WorldMap = EntryType{ID: TypeWorldMap, Title: "Maps", Icon: "🗺️", Description: "a map of the story's world in words: its regions, its places and how far apart they are; written by Story Desk from the map itself, never by hand",
	RecordFields: []records.Field{entryRef("Map of", "The Place it is a map of; the whole world when empty", false),
		{ID: "map", Name: "Map", Type: "text", Description: "The map it is written from, by id", Hidden: true}}}

// TypeLook is the entry type of what a person, a place or a thing looks
// like (forge 394f-1), a child of the entry it describes, so that it is
// switched off with it. It is changed only where its lines are held beside
// the scenes they are from; its id is one that nobody's own type has.
const TypeLook = "looksLike"

// What some lines of a look in words begin with: how somebody sounds, which
// nothing drawn can show, and what nobody says.
const (
	LookVoice = "Voice"
	// Of a place (forge 394g-3): when it is lit how, and what is there that
	// is no shape.
	LookLight   = "Light"
	LookWeather = "Weather"
	LookSounds  = "Sounds"
	LookSmells  = "Smells"
	LookPeople  = "Who is there"
	LookUnsaid  = "Nobody says, so whoever makes it may choose: "
)

// Look is its definition, given to a project with its first look.
var Look = EntryType{ID: TypeLook, Title: "Looks", Icon: "🖌️", Description: "what a person, a place or a thing of the story looks like, line by line, from the scenes that say so and from its author; written where it is held beside those scenes, never by hand",
	RecordFields: []records.Field{entryRef("Look of", "Who or what looks like this", false),
		{ID: "look", Name: "Look", Type: "longText", Description: "Its lines, with where each is from", Hidden: true}}}

// kept are the types whose entries an app keeps itself, and what somebody
// who would change one by hand is told.
var kept = map[string]struct {
	Type EntryType
	Says string
}{
	TypeWorldMap: {WorldMap, "Story Desk writes this entry from the map itself: change the map, and the entry follows"},
	TypeLook:     {Look, "this entry is changed under How it looks, beside the scenes it is from"},
}

// Kept says whether an app keeps the entries of a type itself (forge
// 394g-1): they are read, searched and switched like any other, and changed
// only where they come from.
func Kept(entryType string) bool { _, is := kept[entryType]; return is }

// KeptType is the definition of a type whose entries an app keeps, and
// KeptSays what somebody is told who would change one of them by hand.
func KeptType(entryType string) EntryType { return kept[entryType].Type }
func KeptSays(entryType string) string    { return kept[entryType].Says }

// Met says whether entries of a type are things one meets in a scene, found
// there by their names (forge 81b-1); rules, events, love stories and
// sources are about the story, not in it.
func Met(entryType string) bool {
	switch entryType {
	case TypeWorldRule, TypeWorldMap, TypeLook, "magicRule", "physicalRule", "storyEvent", "romance", "source":
		return false
	}
	return true
}

// alsoCalled is what else a person, place, society or object goes by; its
// names are found in the text as the title is (Entry.Names).
var alsoCalled = records.Field{ID: FieldAliases, Name: "Also called", Type: "text", Description: "Other names it goes by in the story, separated by commas: a nickname, a title, a maiden name"}

var (
	character = EntryType{ID: "character", Title: "Characters", Icon: "🧝", Description: "a person or creature of the story, with who they are, where they live and what they want",
		RecordFields: []records.Field{alsoCalled, text("Age", "How old they are, as the story stands"), choice("Status", "Whether they are alive", "Alive", "Dead", "Missing", "Unknown"),
			entryRef("Home", "The Place they live", false), entryRef("Factions", "The Factions they belong to", true),
			text("Appearance", "What they look like"), longText("Voice", "How they speak: vocabulary, rhythm, tics"), text("Goal", "What they want")}}
	place = EntryType{ID: "place", Title: "Places", Icon: "🏰", Description: "a place of the story: a city, a region, a building, a world",
		RecordFields: []records.Field{alsoCalled, choice("Kind", "What sort of place", "World", "Region", "City", "Building", "Wilderness", "Other"),
			entryRef("Located in", "The Place it lies within", false), text("Climate", "Its weather and seasons")}}
	// society is a people who live by the same customs (forge 81b-1; Tony,
	// 2026-12-26: several in one story, some real, some fictional). It is
	// neither a faction, a group with an aim, nor a place, where they are.
	society = EntryType{ID: "society", Title: "Societies", Icon: "🏛️", Description: "a people of the story who live by the same customs, beliefs and laws: real, based on a real one, or invented; not a faction (a group with an aim) nor a place (where they are)",
		RecordFields: []records.Field{alsoCalled, choice("Real or not", "Whether it existed", "Real", "Based on a real one", "Fictional"),
			text("Modelled on", "For a real one or one based on it: which, such as Regency England"), text("When", "The years it is taken from, such as 1811 to 1820"),
			longText("Differs from history", "What the author changed on purpose, which is never a mistake"),
			entryRef("Where", "The Places they live", true), entryRef("Part of", "The larger Society it lies within: a class, a clan, a people under another's rule", false),
			longText("Ruled by", "Who holds power, and how they come to it"), longText("Classes and kin", "How people rank, marry and inherit"), longText("Lives by", "What they make, grow and trade"),
			longText("Customs", "Manners, feasts and dress"), longText("Beliefs", "Their gods, and what they hold to happen after death; a people may be wrong"),
			longText("Forbidden", "What is never done, and what happens to those who do it"), longText("Speech and names", "Greetings, oaths, words of their own, and how their names sound")}}
	faction = EntryType{ID: "faction", Title: "Factions", Icon: "🛡️", Description: "a group of the story: a house, a guild, an order, a nation",
		RecordFields: []records.Field{alsoCalled, entryRef("Leader", "The Character who leads it", false), entryRef("Seat", "The Place it is based", false), text("Aims", "What it wants")}}
	object = EntryType{ID: "object", Title: "Objects", Icon: "🗡️", Description: "an object that matters to the story: an artefact, a weapon, a book",
		RecordFields: []records.Field{alsoCalled, entryRef("Owner", "The Character who has it", false), entryRef("Location", "The Place it is", false), longText("Powers", "What it can do")}}
	// worldRule is what holds in every book of a world (forge 81b-1; Tony,
	// 2026-12-26: people are reborn in his series). A bible with none says
	// that the dead stay dead.
	worldRule = EntryType{ID: TypeWorldRule, Title: "Rules of the world", Icon: "🌍", Description: "what is always true in this story's world, and every book of it keeps to: whether the dead come back, who, how and with what; with no such entry, the dead stay dead",
		RecordFields: []records.Field{choice("The dead", "What becomes of them", "Stay dead", "Some come back", "All come back"),
			longText("Who comes back", "Which of them, and what decides it"), choice("Come back", "In what body", "Reborn as somebody new", "In their own body", "Either"),
			text("After", "How long it takes, such as within a year, or a hundred years"),
			several("Carried over", "What they bring with them", "Memories", "Skills", "Looks", "A mark", "Nothing"),
			longText("Also true", "Whatever else always holds, in plain words")}}
	magicRule = EntryType{ID: "magicRule", Title: "Magic rules", Icon: "✨", Description: "a rule of the story's magic: what it allows, what it costs and what it never does",
		RecordFields: []records.Field{longText("Allows", "What it makes possible"), longText("Cost", "What using it costs"), longText("Limits", "What it can never do")}}
	storyEvent = EntryType{ID: "storyEvent", Title: "Story events", Icon: "📜", Description: "something that happens in the story or its history, with when and where",
		RecordFields: []records.Field{text("When", "When it happens, in the story's calendar"), entryRef("Where", "The Place it happens", false),
			entryRef("Who", "The Characters involved", true), text("Chapter", "The chapter it is told in")}}
	technology = EntryType{ID: "technology", Title: "Technologies", Icon: "🛰️", Description: "a technology of the story: what it does, how it works and what it cannot do",
		RecordFields: []records.Field{longText("Does", "What it does"), longText("Works by", "How it works, as far as the story says"),
			longText("Limits", "What it cannot do"), text("Since", "When it was invented")}}
	physicalRule = EntryType{ID: "physicalRule", Title: "Physical rules", Icon: "⚛️", Description: "a law of the story's physics, where it follows or departs from real science",
		RecordFields: []records.Field{longText("Rule", "The rule itself"), choice("Basis", "How it relates to real science", "Real", "Extrapolated", "Invented"),
			longText("Consequences", "What follows from it")}}
	clue = EntryType{ID: "clue", Title: "Clues", Icon: "🔎", Description: "a clue of a mystery, true or false, and who knows of it",
		RecordFields: []records.Field{choice("Truth", "Whether it leads to the answer", "True", "Red herring"), entryRef("Points to", "The Characters it points to", true),
			entryRef("Found at", "The Place it is found", false), entryRef("Known by", "The Characters who know of it", true), longText("Means", "What it means, once understood")}}
	romance = EntryType{ID: "romance", Title: "Romances", Icon: "💞", Description: "a love story within the book: who, what draws them and what keeps them apart",
		RecordFields: []records.Field{entryRef("Between", "The Characters", true), longText("Drawn by", "What draws them to each other"),
			longText("Kept apart by", "What stands between them"), longText("Turning points", "The moments it changes, in order")}}
	source = EntryType{ID: "source", Title: "Sources", Icon: "📚", Description: "a fact of the real past the story rests on, where it comes from, and the liberties taken with it",
		RecordFields: []records.Field{longText("Fact", "What is known"), text("From", "The book, archive or page it comes from"), longText("Liberty taken", "What the story changes, on purpose")}}
)

// plain is t under other names, for stories without elves.
func plain(t EntryType, title, icon, description string) EntryType {
	t.Title, t.Icon, t.Description = title, icon, description
	t.RecordFields = slices.Clone(t.RecordFields)
	for i, f := range t.RecordFields {
		if f.Name == "Factions" { // the set calls them groups, the field stays the same one
			f.ID, f.Name, f.Description = fieldID(f.Name), "Groups", "The groups they belong to"
			t.RecordFields[i] = f
		}
	}
	return t
}

// fictionTypes are for a story of any genre.
var fictionTypes = []EntryType{
	plain(character, "People", "🧑", "a person of the story, with who they are, where they live and what they want"),
	plain(place, "Places", "📍", "a place of the story: a town, a house, a room, a country"),
	society,
	plain(faction, "Groups", "👥", "a group of the story with an aim: a family, a company, a club, a gang, a party"),
	plain(object, "Objects", "📦", "an object that matters to the story: a letter, a ring, a weapon"),
	storyEvent, worldRule,
}

var fantasyTypes = []EntryType{character, place, society, faction, object, magicRule, storyEvent, worldRule}

// sciFiTypes are the fantasy set with technologies and physical rules
// in place of magic rules.
var sciFiTypes = []EntryType{character, place, society, faction, object, technology, physicalRule, storyEvent, worldRule}

// Starters are the starter sets, in the order a picker lists them.
var Starters = []Starter{
	{ID: "fiction", Title: "Story bible", Description: "People, places, societies, groups, objects and story events, for a story of any genre", Types: fictionTypes},
	{ID: "mystery", Title: "Mystery story bible", Description: "The story bible with clues, and who knows of them", Types: append(slices.Clone(fictionTypes), clue)},
	{ID: "romance", Title: "Romance story bible", Description: "The story bible with its love stories: what draws two people and what keeps them apart", Types: append(slices.Clone(fictionTypes), romance)},
	{ID: "historical", Title: "Historical story bible", Description: "The story bible with the sources it rests on, and the liberties taken with them", Types: append(slices.Clone(fictionTypes), source)},
	{ID: "fantasy", Title: "Fantasy story bible", Description: "Characters, places, societies, factions, objects, magic rules and story events", Types: fantasyTypes},
	{ID: "scifi", Title: "Sci-fi story bible", Description: "The fantasy set with technologies and physical rules in place of magic", Types: sciFiTypes},
}

// StarterOf is the starter set with id.
func StarterOf(id string) (Starter, bool) {
	for _, s := range Starters {
		if s.ID == id {
			return s, true
		}
	}
	return Starter{}, false
}
