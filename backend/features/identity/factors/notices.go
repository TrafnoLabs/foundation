package factors

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Notice is something about how an account signs in that its person must
// know, in case it was not them. It never carries a code or a secret.
type Notice struct {
	Kind   string
	Method string // the method's name
	Off    bool   // two-factor sign-in is off now
	Left   int    // recovery codes left
	By     string // the day signing in begins to ask (Needed), or the wait ends (LostWaiting)
	Tenant string // which asks for it (TenantAsks)
	// InApp: it goes to the bell alone, since a letter of its own is mailed.
	InApp bool
}

// The notices' kinds.
const (
	Added      = "added"
	Removed    = "removed"
	CodesMade  = "codesMade"
	CodeUsed   = "codeUsed"
	WrongCodes = "wrongCodes"
	WasReset   = "reset"
	Needed     = "needed" // for the secrets they keep (forge 88l-4)
	// forge 88l-6
	LostWaiting = "lostWaiting" // somebody gets back in without the second step
	LostDone    = "lostDone"    // and did
	TenantAsks  = "tenantAsks"  // a tenant asks for it
	// forge 79a-3
	PasswordSet = "passwordSet" // by the link mailed to the private address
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
	case LostWaiting:
		subject, said = "Somebody is getting into your account", fmt.Sprintf("Somebody who knows your password says that they lost their second step. Unless you stop it, they can set up a new one on %s.", n.By)
		then = "If it was you, there is nothing to do but wait. If it was not, stop it in Account › Security and change your password."
	case LostDone:
		subject, said = "You are back in without your second step", "The wait is over: the second steps of your account were taken away, and it was signed out everywhere. Signing in sets up a new one."
	case PasswordSet:
		subject, said = "Your password was changed", "A new password was chosen for your account with the link mailed to your private address, and the account was signed out everywhere."
	case TenantAsks:
		subject, said = "Set up two-factor sign-in", fmt.Sprintf("%s asks for two-factor sign-in. From %s you need it to open %s.", n.Tenant, n.By, n.Tenant)
		then = "You can set it up now, in Account › Security: it takes about a minute."
	case Needed:
		subject, said = "Set up two-factor sign-in", fmt.Sprintf("You keep a password, a key or a sign-in of another service in Axiom, so your account needs a second step for signing in. From %s, signing in asks you to set one up. Everything you connected goes on working.", n.By)
		then = "You can do it now, in Account › Security: it takes an authenticator app on your phone and about a minute."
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

// ToldNeeded tells somebody who keeps secrets without a second step that
// signing in asks for one from by on.
func (k Keeper) ToldNeeded(ctx context.Context, u identity.User, by time.Time) {
	k.tell(ctx, u, Notice{Kind: Needed, By: by.Format("January 2")})
}

// ToldTenantAsks tells somebody without a second step that a tenant of theirs
// asks for one.
func (k Keeper) ToldTenantAsks(ctx context.Context, u identity.User, t identity.Tenant) {
	k.tell(ctx, u, Notice{Kind: TenantAsks, Tenant: t.Name, By: t.AsksFrom().Format("January 2")})
}
