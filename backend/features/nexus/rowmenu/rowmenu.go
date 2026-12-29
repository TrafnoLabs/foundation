// Package rowmenu is what a right-click offers on a channel, a
// conversation or a space wherever they are listed (forge 26m-4): the one
// table of entries, their words, icons and order, for Messaging's side
// panel, the workbench's Spaces view and the guest client. nexus.channels
// says what the person may do (its rows' actions); nexus.mine and
// guest.home turn that into the entries here.
package rowmenu

import "slices"

// Item is one entry, in the shape mui.list's items' menu takes.
type Item struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Icon  string `json:"icon,omitempty"`
	// Divider draws a line above it
	Divider bool `json:"divider,omitempty"`
}

// The entries by id. Whoever draws the menu adds the favorite and the
// link after the first group, which only a browser can do.
const (
	Open          = "open"
	Read          = "read"
	Up            = "up"
	Down          = "down"
	Library       = "library"
	Notifications = "notifications"
	Manage        = "manage"
)

var channel = [][]Item{
	{{ID: Open, Label: "Open", Icon: "open_in_new"}, {ID: Read, Label: "Mark as read", Icon: "done_all"}},
	{{ID: "addPeople", Label: "Add people…", Icon: "person_add"}, {ID: "rename", Label: "Rename…", Icon: "edit"},
		{ID: Up, Label: "Move up", Icon: "arrow_upward"}, {ID: Down, Label: "Move down", Icon: "arrow_downward"}},
	{{ID: "block", Label: "Block…", Icon: "block"}, {ID: "unblock", Label: "Unblock…", Icon: "block"},
		{ID: "leave", Label: "Leave…", Icon: "logout"}, {ID: "archive", Label: "Archive…", Icon: "archive"}},
}

var space = [][]Item{
	{{ID: Library, Label: "Libraries", Icon: "local_library"}, {ID: Notifications, Label: "Notifications…", Icon: "notifications"}},
	{{ID: "newChannel", Label: "New channel…", Icon: "add"}, {ID: Manage, Label: "Manage", Icon: "settings"}},
	{{ID: "leave", Label: "Leave…", Icon: "logout"}},
}

// Channel is a channel's or conversation's menu: actions are those of its
// nexus.channels row, up and down whether another stands above and below.
func Channel(actions []string, unread int, up, down bool) []Item {
	moves := slices.Contains(actions, "move")
	return pick(channel, func(id string) bool {
		switch id {
		case Open:
			return true
		case Read:
			return unread > 0
		case Up:
			return moves && up
		case Down:
			return moves && down
		}
		return slices.Contains(actions, id)
	})
}

// Space is a space's menu; manage tells that the person may manage it.
func Space(actions []string, library, manage bool) []Item {
	return pick(space, func(id string) bool {
		switch id {
		case Notifications:
			return true
		case Library:
			return library
		case Manage:
			return manage
		}
		return slices.Contains(actions, id)
	})
}

func pick(groups [][]Item, has func(id string) bool) []Item {
	out := []Item{}
	for _, g := range groups {
		first := len(out) > 0
		for _, i := range g {
			if has(i.ID) {
				i.Divider, first = first, false
				out = append(out, i)
			}
		}
	}
	return out
}

// Strings reads a row's actions, decoded from JSON.
func Strings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
