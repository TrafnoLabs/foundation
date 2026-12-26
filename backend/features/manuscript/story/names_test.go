package story

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	entries := []Named{
		{ID: "ada", Names: []string{"Ada Okafor", "the Lamplighter"}, Person: true},
		{ID: "will", Names: []string{"Will"}, Person: true},
		{ID: "harrow", Names: []string{"Captain Harrow", "Old Tom"}, Person: true},
		{ID: "vane", Names: []string{"Sir Edmund Vane"}, Person: true},
		{ID: "tom", Names: []string{"Tom Reed", "Old Tom"}, Person: true},
		{ID: "stair", Names: []string{"The Salt Stair"}},
		{ID: "inn", Names: []string{"Salt Stair Inn"}},
		{ID: "elodie", Names: []string{"Élodie"}, Person: true},
		{ID: "mei", Names: []string{"美玲"}, Person: true},
	}
	// Somewhere in the book, somebody will do something for a captain
	book := Read("She said she will ask the captain.")
	for _, c := range []struct {
		text, want, unsure string
		known, not         []string
	}{
		{text: "Ada’s lamp went out. “Dr. Okafor!” he called.", want: "ada 2"},
		{text: "She will not. Will you?", want: ""},
		{text: "Then Will laughed. Will you ever learn?", want: "will 2"},
		{text: "WILL! ADA!", want: "ada 1"},
		{text: "The lamplighter came; so did the Lamplighter.", want: "ada 1"},
		{text: "They climbed the Salt Stair to the Salt Stair Inn.", want: "stair 1, inn 1"},
		{text: "It rubbed salt on the stair.", want: ""},
		{text: "A captain waved. Captain Harrow, Harrow to his friends, waved back.", want: "harrow 2"},
		{text: "“Sir Edmund!” Edmund turned. Nobody calls a sir Sir alone.", want: "vane 2"},
		{text: "Old Tom slept.", unsure: "Old Tom: harrow tom"},
		{text: "Reed yawned. Old Tom slept.", want: "tom 2"},
		{text: "Old Tom slept.", known: []string{"harrow"}, want: "harrow 1"},
		{text: "Old Tom slept.", not: []string{"harrow"}, want: "tom 1"},
		{text: "E\u0301lodie sang.", want: "elodie 1"},
		{text: "美玲笑了。美玲走了。", want: "mei 2"},
		{text: "He met Ada. Okafor was her name.", want: "ada 2"},
	} {
		scene := Read(c.text)
		found, unsure := NewFinder(entries, []Text{book, scene}).Find(scene, c.known, c.not)
		var got, asks []string
		for _, m := range found {
			got = append(got, fmt.Sprintf("%s %d", m.Entry, m.Count))
		}
		for _, u := range unsure {
			slices.Sort(u.Entries)
			asks = append(asks, u.Name+": "+strings.Join(u.Entries, " "))
		}
		if strings.Join(got, ", ") != c.want || strings.Join(asks, ", ") != c.unsure {
			t.Errorf("%q: found %q, unsure %q; want %q, %q", c.text, got, asks, c.want, c.unsure)
		}
	}
}
