package hello_test

import (
	"fmt"
	"testing"
)

const greetPath = `["top","greet","form","greet"]`

func (c *client) openTab(session, tab string) {
	c.send(fmt.Sprintf(`{"type":"ui.open","session":%q,"tab":%q,"page":"hello/main"}`, session, tab))
}

func (c *client) greet(session, name string) {
	c.send(fmt.Sprintf(`{"type":"ui.event","session":%q,"handler":"hello-onGreet","path":%s,"payload":{"name":%q}}`, session, greetPath, name))
}

// Forge 099-071: one person's two windows on the same tab each run a
// session of their own, which answers to its own window.
func TestTwoWindowsOfOnePerson(t *testing.T) {
	st := newStack(t)
	laptop, phone := st.connect(1), st.connect(1)
	laptop.openTab("tab_a", "tab")
	laptop.await(`"type":"ui.tree"`, `"session":"tab_a"`)
	laptop.greet("tab_a", "Ada")
	laptop.await(`"session":"tab_a"`, `Hello, Ada!`)

	// The second window begins where the person was in the first
	phone.openTab("tab_b", "tab")
	phone.await(`"type":"ui.tree"`, `"session":"tab_b"`, `Hello, Ada!`)
	phone.greet("tab_b", "Phone")
	phone.await(`"session":"tab_b"`, `Hello, Phone!`)
	laptop.greet("tab_a", "Laptop")
	laptop.await(`"session":"tab_a"`, `Hello, Laptop!`)

	// A reload resumes the window's own session, not the other's
	again := st.connect(1)
	again.openTab("tab_b", "tab")
	again.await(`"type":"ui.tree"`, `"session":"tab_b"`, `Hello, Phone!`)

	// Nobody else resumes the tab
	other := st.connect(2)
	other.openTab("tab_c", "tab")
	other.await(`"type":"ui.error"`, `"session_taken"`)
}

// A duplicated browser tab opens the very session its original has: the
// original is told, and goes on in a session of its own.
func TestADuplicatedWindow(t *testing.T) {
	st := newStack(t)
	first, second := st.connect(1), st.connect(1)
	first.openTab("tab_a", "tab")
	first.await(`"type":"ui.tree"`, `"session":"tab_a"`)
	first.greet("tab_a", "Ada")
	first.await(`Hello, Ada!`)

	second.openTab("tab_a", "tab")
	second.await(`"type":"ui.tree"`, `Hello, Ada!`)
	first.await(`"type":"ui.error"`, `"session":"tab_a"`, `"session_moved"`)
	// What it asks of the session it lost is refused, never ignored
	first.greet("tab_a", "Nobody")
	first.await(`"type":"ui.error"`, `"session_not_open"`)

	first.openTab("tab_b", "tab")
	first.await(`"type":"ui.tree"`, `"session":"tab_b"`, `Hello, Ada!`)
	first.greet("tab_b", "First")
	first.await(`"session":"tab_b"`, `Hello, First!`)
	second.greet("tab_a", "Second")
	second.await(`"session":"tab_a"`, `Hello, Second!`)

	// The same connection opening its session again keeps it
	second.openTab("tab_a", "tab")
	second.await(`"type":"ui.tree"`, `Hello, Second!`)
	second.greet("tab_a", "Still here")
	second.await(`Hello, Still here!`)
}
