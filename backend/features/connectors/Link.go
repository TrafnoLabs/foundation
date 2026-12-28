package connectors

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Links (forge 83b-1, documentation/Connectors.md › Built in forge 83b-1)
// are the second way a person signs a connection in, beside OAuth: a
// service that makes a page for one person and one sign-in when it is
// asked with the connection's own keys, and that is asked for the result
// afterwards (Plaid's hosted page). The type's adapter makes the page,
// asks how it went and gives up what it got (adapter.Linker), over cx.link;
// Foundation keeps the token as it keeps an OAuth sign-in's.
//
// A service whose person makes a code on its own site and brings it here
// (SimpleFIN's setup token, forge 83b-3) has a link with a Code: no page is
// opened, and the adapter trades the code for the token (adapter.Impl's
// Claim). A code is sent once with the sign-in and kept nowhere.

// Link is a type's sign-in on a page its service makes: Type.Link.
type Link struct {
	// Title names what the person signs in to on the button: "your bank".
	Title string `json:"title"`
	// Note is what a person should know before they begin, in a sentence.
	Note string `json:"note,omitempty"`
	// Leaving is what a person should know before the connection is
	// deleted, in a sentence.
	Leaving string `json:"leaving,omitempty"`
	// Code, for a service that gives its person a code to bring here, is
	// what is asked for; nil for one that makes a page.
	Code *LinkCode `json:"code,omitempty"`
}

// LinkCode is the code a person brings from a service: Link.Code.
type LinkCode struct {
	// Title names it as the service does: "Setup token".
	Title string `json:"title"`
	// Note says where to get it, in a sentence.
	Note string `json:"note,omitempty"`
	// Page is where it is made, an https address.
	Page string `json:"page,omitempty"`
}

// CheckLink checks a type's link metadata.
func CheckLink(t Type) []Problem {
	c := &checker{}
	if t.Link == nil {
		return nil
	}
	if t.NoConnection {
		c.add("link", "a type that needs no connection signs nobody in")
	}
	if t.OAuth != nil {
		c.add("link", "a type signs in with oauth or with a link, not both")
	}
	if strings.TrimSpace(t.Link.Title) == "" {
		c.add("link.title", "say what the person signs in to, such as your bank")
	}
	if co := t.Link.Code; co != nil {
		if strings.TrimSpace(co.Title) == "" {
			c.add("link.code.title", "name the code as the service does")
		}
		if co.Page != "" && !strings.HasPrefix(co.Page, "https://") {
			c.add("link.code.page", "an https address")
		}
	}
	return c.out
}

// Link ops.
const (
	LinkStart  = "start"
	LinkFinish = "finish"
	LinkUnlink = "unlink"
	LinkClaim  = "claim"
)

// LinkRequest is a cx.link body.
type LinkRequest struct {
	Op string `json:"op"` // start, finish, unlink or claim
	// Return is where the service sends the browser when the person is
	// done, for start.
	Return string `json:"return,omitempty"`
	// Person names the person to the service without saying who they are.
	Person string `json:"person,omitempty"`
	// Session is start's, for finish.
	Session json.RawMessage `json:"session,omitempty"`
	// Code is what the person brought, for claim. It is a secret: nothing
	// logs or keeps it.
	Code string `json:"code,omitempty"`
}

// LinkReply is a cx.link reply: the page and the session of a start, the
// token and who signed in of a finish or a claim. A finish of a sign-in that is not
// done is a notFound error.
type LinkReply struct {
	URL     string          `json:"url,omitempty"`
	Session json.RawMessage `json:"session,omitempty"`
	Token   string          `json:"token,omitempty"`
	Account string          `json:"account,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// LinkSubject asks a connection's type to sign it in on a page of its
// service: cx.link.<tenant>.<type>.<connection>, answered by the type's
// adapter with a Linker.
func LinkSubject(tenant uint64, typ, connection string) string {
	return fmt.Sprintf("cx.link.%d.%s.%s", tenant, Token(typ), connection)
}

// LinkSubjects are every link request for typ, in every tenant.
func LinkSubjects(typ string) string { return fmt.Sprintf("cx.link.*.%s.*", Token(typ)) }

// TenantLinkSubjects are the link requests for typ in one tenant.
func TenantLinkSubjects(tenant uint64, typ string) string {
	return fmt.Sprintf("cx.link.%d.%s.*", tenant, Token(typ))
}

// ParseLinkSubject splits a link subject.
func ParseLinkSubject(subject string) (uint64, string, string, error) {
	return ParseReceiveSubject(strings.Replace(subject, "cx.link.", "cx.receive.", 1))
}
