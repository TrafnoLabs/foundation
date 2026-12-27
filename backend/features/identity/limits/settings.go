package limits

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// SectionID is the settings section of the limits, app scope only.
const SectionID = "identity.limits"

// Settings are how many wrong passwords are let through.
type Settings struct {
	AccountTries   int `json:"accountTries"`
	AddressTries   int `json:"addressTries"`
	Minutes        int `json:"minutes"`
	ElsewhereTries int `json:"elsewhereTries"`
}

// DefaultSettings are the limits nobody changed.
var DefaultSettings = Settings{AccountTries: 10, AddressTries: 50, Minutes: 15, ElsewhereTries: 100}

func (s Settings) withDefaults() Settings {
	for _, f := range []struct {
		v *int
		d int
	}{{&s.AccountTries, DefaultSettings.AccountTries}, {&s.AddressTries, DefaultSettings.AddressTries},
		{&s.Minutes, DefaultSettings.Minutes}, {&s.ElsewhereTries, DefaultSettings.ElsewhereTries}} {
		if *f.v <= 0 {
			*f.v = f.d
		}
	}
	return s
}

// Contribute registers the section on config.Sections.
func Contribute(reg *extensions.Registry) {
	defaults, _ := json.Marshal(DefaultSettings)
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 119, Source: "identity"},
		Title:       "Sign-in limits",
		Description: "How many wrong passwords are let through before signing in has to wait. The right password clears an account's count at that address.",
		Category:    []string{"System", "Sign-in"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(schema),
		Defaults:    defaults,
		Version:     1,
	})
}

const schema = `{
  "type": "object",
  "properties": {
    "accountTries": {"type": "integer", "title": "For one account at one address", "description": "Wrong passwords for one account from one address, in the minutes below", "min": 3, "max": 1000},
    "addressTries": {"type": "integer", "title": "For one address", "description": "Wrong passwords from one address, whatever the account, in the minutes below; people in one office often share an address", "min": 3, "max": 10000},
    "minutes": {"type": "integer", "title": "Minutes", "description": "How long it takes for all of them to be allowed again; they come back one by one", "min": 1, "max": 1440},
    "elsewhereTries": {"type": "integer", "title": "For one account from new addresses, an hour", "description": "Wrong passwords for one account from all the addresses it was not signed in from in the last 30 days. Its own addresses are not held back by these.", "min": 3, "max": 100000}
  }
}`
