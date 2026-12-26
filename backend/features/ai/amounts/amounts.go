// Package amounts says what AI use cost as whoever paid for it counts it
// (forge 250b-3): in the AI credits of a tenant that pays with them, a cent
// each, else in dollars.
package amounts

import (
	"context"
	"math"
	"strconv"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
)

var inCredits atomic.Pointer[func(context.Context, features.Principal) bool]

// SetInCredits sets who counts AI use in credits (the credits feature, wired
// at start); without it nobody does.
func SetInCredits(f func(context.Context, features.Principal) bool) { inCredits.Store(&f) }

// InCredits reports whether a principal counts AI use in credits.
func InCredits(ctx context.Context, p features.Principal) bool {
	f := inCredits.Load()
	return f != nil && (*f)(ctx, p)
}

// Text is an amount: "$1.25", or "125 credits".
func Text(usd float64, credits bool) string {
	n := number(usd, credits)
	if !credits {
		return n
	}
	if n == "1" {
		return "1 credit"
	}
	return n + " credits"
}

// Of is an amount of a larger one: "$1.25 of $5.00", or "125 of 500 credits".
func Of(usd, all float64, credits bool) string {
	return number(usd, credits) + " of " + Text(all, credits)
}

// number is an amount without its unit's name. What is too little to show is
// said to be less than the least shown, never nothing.
func number(usd float64, credits bool) string {
	sign := ""
	if usd < 0 {
		sign, usd = "-", -usd
	}
	if credits {
		tenths := math.Round(usd * 1000)
		if usd > 0 && tenths == 0 {
			return sign + "less than 0.1"
		}
		return sign + strconv.FormatFloat(tenths/10, 'f', -1, 64)
	}
	if usd > 0 && usd < 0.01 {
		if usd < 0.0001 {
			return sign + "less than $0.0001"
		}
		return sign + "$" + strconv.FormatFloat(math.Round(usd*10_000)/10_000, 'f', -1, 64)
	}
	return sign + "$" + strconv.FormatFloat(math.Round(usd*100)/100, 'f', 2, 64)
}
