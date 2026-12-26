package rowmenu

import (
	"strings"
	"testing"
)

func ids(items []Item) string {
	var out []string
	for _, i := range items {
		if i.Divider {
			out = append(out, "-")
		}
		out = append(out, i.ID)
	}
	return strings.Join(out, " ")
}

func TestMenus(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{ids(Channel(nil, 0, false, false)), "open"},
		{ids(Channel([]string{"archive", "move", "rename", "addPeople", "leave"}, 2, true, false)), "open read - addPeople rename up - leave archive"},
		{ids(Channel([]string{"addPeople", "block"}, 0, true, true)), "open - addPeople - block"},
		{ids(Space(nil, false, false)), "notifications"},
		{ids(Space([]string{"leave", "newChannel"}, true, true)), "library notifications - newChannel manage - leave"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if channel[1][0].Divider || space[1][0].Divider {
		t.Error("a menu changed the table")
	}
}
