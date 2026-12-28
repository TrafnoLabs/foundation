package livetest_test

import (
	"fmt"
	"testing"
)

const greetPath = `["top","greet","form","greet"]`

func (c *client) openTab(session, tab string) {
	c.send(fmt.Sprintf(`{"type":"ui.open","session":%q,"tab":%q,"page":"demo/main"}`, session, tab))
}

func (c *client) greet(session, name string) {
	c.send(fmt.Sprintf(`{"type":"ui.event","session":%q,"handler":"demo-onGreet","path":%s,"payload":{"name":%q},"trace":"5e1f"}`, session, greetPath, name))
}

// greeted greets and waits until what it changed is kept, for a window
// opened next begins from that.
func (c *client) greeted(session, name string) {
	c.t.Helper()
	c.greet(session, name)
	c.await(fmt.Sprintf(`"session":%q`, session), "Hello, "+name+"!")
	c.await(`"type":"ui.done"`, fmt.Sprintf(`"session":%q`, session))
}

// Forge 099-071: one person's two windows on the same tab each run a
// session of their own, which answers to its own window.
func TestTwoWindowsOfOnePerson(t *testing.T) {
	st := newStack(t)
	laptop, phone := st.connect(1), st.connect(1)
	laptop.openTab("tab_a", "tab")
	laptop.await(`"type":"ui.tree"`, `"session":"tab_a"`)
	laptop.greeted("tab_a", "Ada")

	// The second window begins where the person was in the first
	phone.openTab("tab_b", "tab")
	phone.await(`"type":"ui.tree"`, `"session":"tab_b"`, `Hello, Ada!`)
	phone.greeted("tab_b", "Phone")
	laptop.greeted("tab_a", "Laptop")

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
	first.greeted("tab_a", "Ada")

	second.openTab("tab_a", "tab")
	second.await(`"type":"ui.tree"`, `Hello, Ada!`)
	first.await(`"type":"ui.error"`, `"session":"tab_a"`, `"session_moved"`)
	// What it asks of the session it lost is refused, never ignored
	first.greet("tab_a", "Nobody")
	first.await(`"type":"ui.error"`, `"session_not_open"`)

	first.openTab("tab_b", "tab")
	first.await(`"type":"ui.tree"`, `"session":"tab_b"`, `Hello, Ada!`)
	first.greeted("tab_b", "First")
	second.greeted("tab_a", "Second")

	// The same connection opening its session again keeps it
	second.openTab("tab_a", "tab")
	second.await(`"type":"ui.tree"`, `Hello, Second!`)
	second.greeted("tab_a", "Still here")
}
