package factors

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Notice is something about how an account signs in that its person must
// know, in case it was not them. It never carries a code or a secret.
type Notice struct {
	Kind   string
	Method string // the method's name
	Off    bool   // two-factor sign-in is off now
	Left   int    // recovery codes left
}

// The notices' kinds.
const (
	Added      = "added"
	Removed    = "removed"
	CodesMade  = "codesMade"
	CodeUsed   = "codeUsed"
	WrongCodes = "wrongCodes"
	WasReset   = "reset"
)

// Text is the notice in words.
func (n Notice) Text() (subject, body string) {
	var said, then string
	then = "If this was not you, change your password in Account › Security, and look there at how you sign in."
	switch n.Kind {
	case Added:
		subject, said = "A way to sign in was added", fmt.Sprintf("“%s” is now a second step for signing in to your account. Signing in elsewhere asks for it, and other browsers were signed out if it is the first.", n.Method)
	case Removed:
		subject, said = "A way to sign in was removed", fmt.Sprintf("“%s” is no longer a second step for signing in to your account.", n.Method)
		if n.Off {
			subject, said = "Two-factor sign-in is off", fmt.Sprintf("“%s” was removed, which was the last one: your password alone signs in to your account now.", n.Method)
		}
	case CodesMade:
		subject, said = "You have new recovery codes", "New recovery codes were made for your account. The ones before no longer work."
	case CodeUsed:
		subject, said = "A recovery code was used", fmt.Sprintf("Somebody signed in to your account with a recovery code. %s left.", codes(n.Left))
		if n.Left < 3 {
			said += " Make new ones in Account › Security."
		}
	case WrongCodes:
		subject, said = "Someone may have your password", fmt.Sprintf("Somebody gave the right password for your account and then %d wrong codes in a row. They were not let in.", tellAfter)
		then = "If this was not you, change your password now, in Account › Security."
	case WasReset:
		subject, said = "Two-factor sign-in was reset", "An administrator took away the second steps of your account and signed it out everywhere. Your next sign-in sets up a new one."
		then = "If you did not ask for this, tell the administrator."
	}
	return subject, said + "\n\n" + then
}

func codes(n int) string {
	switch n {
	case 0:
		return "None are"
	case 1:
		return "One is"
	}
	return fmt.Sprintf("%d are", n)
}

var installed atomic.Pointer[func(context.Context, identity.User, Notice)]

// Install sets who sends the notices (wired by serve).
func Install(tell func(ctx context.Context, u identity.User, n Notice)) { installed.Store(&tell) }

func (k Keeper) tell(ctx context.Context, u identity.User, n Notice) {
	tell := k.Tell
	if tell == nil {
		if p := installed.Load(); p != nil {
			tell = *p
		}
	}
	if tell != nil {
		tell(ctx, u, n)
	}
}

// ToldAdded tells the person that a method came into use, once the
// caller's transaction has ended.
func (k Keeper) ToldAdded(ctx context.Context, u identity.User, name string) {
	k.tell(ctx, u, Notice{Kind: Added, Method: strings.TrimSpace(name)})
}
