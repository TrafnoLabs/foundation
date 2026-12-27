package story

import (
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

func TestWhereASentenceSaysAPlaceIs(t *testing.T) {
	s := &Story{}
	for id, names := range map[string][]string{"K": {"Corrow Keep", "the Keep"}, "T": {"Tolland"}, "H": {"The harbour"}, "M": {"St. Maur's"}} {
		s.View.Entries = append(s.View.Entries, chronicleservice.EntryView{ID: id, Type: "place", Title: names[0], Names: names})
	}
	names := s.placeNames()
	for text, want := range map[string]string{
		"Tolland lay two days' ride north of the harbour.":                                     "T from H n 2 days horse",
		"Two days’ ride north of the harbour lay Tolland, grey and shut.":                      "T from H n 2 days horse",
		"The Keep, three days' walk from Tolland, had no lamps lit.":                           "K from T 3 days foot",
		"The Keep stood to the north-east of Tolland.":                                         "K from T ne",
		"It was forty miles from Tolland to the harbour.":                                      "H from T 64 km",
		"They rode south from Corrow Keep to Tolland in a day.":                                "T from K s 1 days",
		"The voyage from Tolland to St. Maur’s took six days.":                                 "M from T 6 days",
		"It is a week's march between Tolland and the Keep.":                                   "K from T 7 days foot",
		"From the Keep she could see the harbour and its boats.":                               "H from K near",
		"She could see St. Maur's from the harbour.":                                           "M from H near",
		"The harbour was within sight of Tolland.":                                             "H from T near",
		"He said that Tolland was ten leagues west of the Keep.":                               "T from K w 48 km",
		"Three hours' walk from here, Tolland was burning.":                                    "",
		"Tolland is not north of the harbour.":                                                 "",
		"If Tolland were two days north of the harbour, they would be late.":                   "",
		"Tolland was in the north of the Keep's lands.":                                        "",
		"Tolland was a day's ride south of the Keep, and she had never wanted to see it less.": "T from K s 1 days horse",
		"“Tolland is a day's ride south of the Keep,” said the boy, who had never been there.": "T from K s 1 days horse",
		"It was never true that Tolland lay south of the Keep.":                                "",
		"Was Tolland two days north of the harbour?":                                           "",
		"She left Tolland and thought of the harbour for three days.":                          "",
		"The harbour lay two days north of here.":                                              "H from T n 2 days",
		"She walked from the Keep to the harbour.":                                             "",
		"A harbour lay north of Tolland.":                                                      "",
		"The road from Tolland to the Keep ran north, two days on horseback.":                  "K from T 2 days horse",
	} {
		here := ""
		if text == "The harbour lay two days north of here." {
			here = "T"
		}
		got := ""
		for _, b := range names.where(text, here) {
			got = b.Of + " from " + b.From
			if b.Way != "" {
				got += " " + b.Way
			}
			if b.Days > 0 {
				got += fmt.Sprintf(" %g days", b.Days)
			}
			if b.Km > 0 {
				got += fmt.Sprintf(" %.0f km", b.Km)
			}
			if b.By != "" {
				got += " " + b.By
			}
			if b.Near {
				got += " near"
			}
		}
		if got != want {
			t.Errorf("%s\n  says %q, not %q", text, got, want)
		}
	}
}
