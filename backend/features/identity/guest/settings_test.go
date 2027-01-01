package guest

import "testing"

// A second deployment names its own guest host; everybody else's stays.
func TestGuestDefaults(t *testing.T) {
	for host, want := range map[string]string{
		"":                   `{"hosts":["chat.trafnoai.com"],"brand":{"name":"Axiom","logo":""}}`,
		"guests.example.com": `{"hosts":["guests.example.com"],"brand":{"name":"Axiom","logo":""}}`,
	} {
		if got := string(guestDefaults(host)); got != want {
			t.Errorf("guestDefaults(%q) = %s, want %s", host, got, want)
		}
	}
}
