package guest

import (
	"encoding/json"
	"os"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The settings sections (forge 68b-1), app scope only: what belongs to the
// deployment rather than to one tenant.
const (
	MailSectionID  = "identity.mail"
	GuestSectionID = "identity.guest"
)

// Mail is the identity.mail section: the deployment's mail sender, a
// mail.transport@1 connection in the root tenant, for what belongs to no
// one tenant (guests' sign-in codes, digests).
type Mail struct {
	Connection string `json:"connection"`
	From       string `json:"from"`
	FromName   string `json:"fromName"`
	ReplyTo    string `json:"replyTo"`
}

// Brand is what the guest sign-in page shows.
type Brand struct {
	Name string `json:"name"`
	Logo string `json:"logo"`
}

// Hosts is the identity.guest section: the guest hosts, the first being
// where links point, and the brand.
type Hosts struct {
	Hosts []string `json:"hosts"`
	Brand Brand    `json:"brand"`
}

// guestDefaults is the identity.guest section until somebody sets it. host,
// from $FOUNDATION_GUEST_HOST, is a deployment's own guest host, so that a
// second deployment beside the first never sends its guests to the first one's.
func guestDefaults(host string) json.RawMessage {
	if host == "" {
		host = "chat.trafnoai.com"
	}
	out, _ := json.Marshal(Hosts{Hosts: []string{host}, Brand: Brand{Name: "Axiom"}})
	return out
}

// Contribute registers the sections on config.Sections.
func Contribute(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: MailSectionID, Order: 120, Source: "identity"},
		Title:       "Deployment mail sender",
		Description: "The mail connection the deployment sends from when a message belongs to no one tenant, such as a guest's sign-in code: a mail.transport@1 connection in the root tenant (Amazon SES's SMTP, say). Without it guests cannot sign in.",
		Category:    []string{"System", "Guests"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(mailSchema),
		Defaults:    json.RawMessage(`{"connection": "", "from": "", "fromName": "", "replyTo": ""}`),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: GuestSectionID, Order: 121, Source: "identity"},
		Title:       "Guest hosts",
		Description: "Where guests sign in: the hosts of the guest client, such as chat.trafnoai.com, the first being where invitation links point, and the name and logo its sign-in page shows. Guests sign in only on these hosts, and members never there.",
		Category:    []string{"System", "Guests"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(hostsSchema),
		Defaults:    guestDefaults(os.Getenv("FOUNDATION_GUEST_HOST")),
		Version:     1,
	})
}

const mailSchema = `{
  "type": "object",
  "properties": {
    "connection": {"type": "string", "title": "Mail connection", "description": "The id of a mail.transport@1 connection in the root tenant"},
    "from": {"type": "string", "title": "From address", "description": "Empty: the connection's own"},
    "fromName": {"type": "string", "title": "From name"},
    "replyTo": {"type": "string", "title": "Reply-to address"}
  }
}`

const hostsSchema = `{
  "type": "object",
  "properties": {
    "hosts": {"type": "array", "title": "Guest hosts", "description": "Host names, such as chat.trafnoai.com; the first is where links point", "items": {"type": "string"}},
    "brand": {"type": "object", "title": "Brand", "properties": {
      "name": {"type": "string", "title": "Name"},
      "logo": {"type": "string", "title": "Logo address"}
    }}
  }
}`
