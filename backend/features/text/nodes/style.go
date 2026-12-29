package textnodes

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// Style check node ids (forge 35f-1): deterministic, no model.
const (
	ReadabilityID = "text.readability"
	RepetitionID  = "text.repetition"
	GlossaryID    = "text.glossary"
	// TechnicalID and KindCheckID are the technical writer's (forge 35f-2)
	TechnicalID = "text.technicalStyle"
	KindCheckID = "text.kindCheck"
)

const findingsDescription = "What it found, in the text's order: [{kind, quote, start, end, message}], quote exactly as the text has it (for a comment anchored to it), start and end character offsets (end exclusive)"

// contributeStyle registers the writer modes' shared checks (forge 35f-1).
func contributeStyle(reg *extensions.Registry) {
	textPin := cognition.Pin{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The text to check, such as a page's derived Markdown; empty when unconnected"}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadabilityID, Source: source, Order: 476}, Title: "Readability", Category: "Text",
		Description: "Measures how easy a text is to read, without a model: its sentences and words, words per sentence, the Flesch reading ease (higher is easier; 60 to 70 is plain English, under 30 hard), the share of sentences that look passive (a form of be before a past participle), and findings for each sentence longer than Max words and each passive one. For a writer mode's checks, turned into comments on their quotes.",
		Example:     "Readability of the page's text with Max words 25, then a comment on each finding",
		Tags:        []string{"writing", "style", "check", "readability", "flesch", "passive"},
		Config:      json.RawMessage(`{"type":"object","properties":{"maxWords":{"type":"integer","title":"Max words","description":"The longest sentence it lets pass; 25 when 0"}}}`),
		Sample:      cognition.Values{"readingEase": 65.0, "wordsPerSentence": 14.0, "passiveShare": 0.1, "sentences": 10, "words": 140, "findings": []any{}},
		Pins: cognition.Pins{
			In: []cognition.Pin{textPin, {ID: "maxWords", Name: "Max words", Type: "number", Optional: true, Description: "The longest sentence it lets pass, in place of its config's"}},
			Out: []cognition.Pin{
				cognition.DataPin("readingEase", "Reading ease", "number", "The Flesch reading ease: higher is easier"),
				cognition.DataPin("wordsPerSentence", "Words per sentence", "number", "The average sentence's length in words"),
				cognition.DataPin("passiveShare", "Passive share", "number", "The share of sentences that look passive, 0 to 1"),
				cognition.DataPin("sentences", "Sentences", "number", "How many sentences"),
				cognition.DataPin("words", "Words", "number", "How many words"),
				cognition.DataPin("findings", "Findings", "json", findingsDescription+"; kind long or passive"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ MaxWords int }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			s, _ := cognition.Get[string](in, "text")
			if n, err := cognition.Get[float64](in, "maxWords"); err == nil && n > 0 {
				c.MaxWords = int(n)
			}
			r := text.ReadabilityOf(s, c.MaxWords)
			findings, err := plain(r.Findings)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"readingEase": r.ReadingEase, "wordsPerSentence": r.WordsPerSentence, "passiveShare": r.PassiveShare,
				"sentences": r.Sentences, "words": r.Words, "findings": findings}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RepetitionID, Source: source, Order: 477}, Title: "Repetition", Category: "Text",
		Description: "Finds repeated words without a model: a word of four letters or more (not a stop word) used again within Window words, once per window, and sentences that open with the same word as the one before. For a writer mode's checks, turned into comments on their quotes.",
		Example:     "Repetition in the chapter's text with Window 30, then a comment on each finding",
		Tags:        []string{"writing", "style", "check", "repetition", "echo"},
		Config:      json.RawMessage(`{"type":"object","properties":{"window":{"type":"integer","title":"Window","description":"How many words apart a repeat counts; 30 when 0"}}}`),
		Sample:      cognition.Values{"findings": []any{}},
		Pins: cognition.Pins{
			In:  []cognition.Pin{textPin, {ID: "window", Name: "Window", Type: "number", Optional: true, Description: "How many words apart a repeat counts, in place of its config's"}},
			Out: []cognition.Pin{cognition.DataPin("findings", "Findings", "json", findingsDescription+"; kind repetition or opening")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Window int }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			s, _ := cognition.Get[string](in, "text")
			if n, err := cognition.Get[float64](in, "window"); err == nil && n > 0 {
				c.Window = int(n)
			}
			findings, err := plain(text.Repetitions(s, c.Window))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"findings": findings}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: GlossaryID, Source: source, Order: 478}, Title: "Glossary check", Category: "Text",
		Description: "Checks a text against a glossary without a model: a term written in another case (Javascript for JavaScript; a capital at a sentence's start is fine) and the forms a term's entry says to avoid, as whole words ignoring case. Terms is [{term, avoid?: [forms]}], such as a writing project's glossary. For a writer mode's checks, turned into comments on their quotes.",
		Example:     `Glossary check of the page's text with Terms [{term: "sign in", avoid: ["log in", "login"]}]`,
		Tags:        []string{"writing", "style", "check", "glossary", "terminology", "consistency"},
		Sample:      cognition.Values{"findings": []any{}},
		Pins: cognition.Pins{
			In:  []cognition.Pin{textPin, {ID: "terms", Name: "Terms", Type: "json", Optional: true, Description: "The glossary: [{term, avoid?: [forms]}]"}},
			Out: []cognition.Pin{cognition.DataPin("findings", "Findings", "json", findingsDescription+"; kind glossary")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			var terms []text.Term
			if raw, err := json.Marshal(in["terms"]); err == nil && in["terms"] != nil {
				_ = json.Unmarshal(raw, &terms)
			}
			findings, err := plain(text.GlossaryCheck(s, terms))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"findings": findings}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TechnicalID, Source: source, Order: 479}, Title: "Technical style", Category: "Text",
		Description: "Checks a technical page's Markdown against a plain house style without a model: headings in sentence case, the reader spoken to as you (not the user, not we), the present tense, and one idea per numbered step. Fenced code is skipped. For the technical writer's checks, turned into comments on their quotes.",
		Example:     "Technical style of the page's Markdown, then a comment on each finding",
		Tags:        []string{"writing", "style", "check", "technical", "documentation", "house style"},
		Sample:      cognition.Values{"findings": []any{}},
		Pins: cognition.Pins{
			In:  []cognition.Pin{textPin},
			Out: []cognition.Pin{cognition.DataPin("findings", "Findings", "json", findingsDescription+"; kind heading, person, tense or step")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, _ := cognition.Get[string](in, "text")
			findings, err := plain(text.TechnicalStyle(s))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"findings": findings}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: KindCheckID, Source: source, Order: 480}, Title: "Page kind check", Category: "Text",
		Description: "Checks a page's Markdown against its kind without a model: the sections the kind expects (a tutorial's Before you begin and Next steps, a how-to's and an SOP's numbered Steps, an SOP's Purpose and Scope, release notes' New and Fixed, a decision record's Status, Context, Decision and Consequences) and no long background before a how-to's steps. Kinds: tutorial, howto, reference, explanation, sop, releaseNotes, adr; any other checks nothing.",
		Example:     "Page kind check of the page's Markdown with Kind howto, then a comment on each finding",
		Tags:        []string{"writing", "check", "technical", "documentation", "diataxis", "structure"},
		Config:      json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","enum":["tutorial","howto","reference","explanation","sop","releaseNotes","adr"],"description":"The page's kind when the kind input is unconnected"}}}`),
		Sample:      cognition.Values{"findings": []any{}},
		Pins: cognition.Pins{
			In:  []cognition.Pin{textPin, {ID: "kind", Name: "Kind", Type: "string", Optional: true, Description: "The page's kind, in place of its config's"}},
			Out: []cognition.Pin{cognition.DataPin("findings", "Findings", "json", findingsDescription+"; kind section, quoting the page's first line")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Kind string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			s, _ := cognition.Get[string](in, "text")
			if k, _ := cognition.Get[string](in, "kind"); k != "" {
				c.Kind = k
			}
			findings, err := plain(text.KindCheck(s, c.Kind))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"findings": findings}, "", nil
		},
	})
}
