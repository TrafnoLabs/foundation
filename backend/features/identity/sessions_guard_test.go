package identity_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A session begins with Sessions.Begin, which asks for the second step.
// Continue, Passed and Proved begin one without asking, for somebody who is
// signed in already or has just passed it, so whoever calls them is named here
// (forge 88l-2).
func TestWhoBeginsSessions(t *testing.T) {
	const impl = "identity/services/identityservice/impl/"
	allowed := []string{
		"identity/SecondStep.go",
		impl + "Factors.go",       // turning two-factor sign-in on or off ends every other session
		impl + "Passkeys.go",      // a passkey that checked the person, which is both steps
		impl + "Setup.go",         // the deployment's first account, made just now
		impl + "Step.go",          // the step itself
		impl + "SwitchTenant.go",  // signed in, going to another tenant
		impl + "UpdateAccount.go", // signed in, with a new password
	}
	calls := regexp.MustCompile(`\.(Continue|Passed|Proved)\(`)
	var found []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), `backend/features/identity"`) && calls.Match(raw) || strings.HasSuffix(path, "identity/SecondStep.go") {
			found = append(found, filepath.ToSlash(strings.TrimPrefix(path, "../")))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Sort(found); !slices.Equal(found, allowed) {
		t.Errorf("sessions begin without a second step in %v, not %v", found, allowed)
	}
}
