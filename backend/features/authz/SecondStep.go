package authz

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// SecondStep tells whether a person's sign-in asks for a second step.
type SecondStep func(ctx context.Context, p features.Principal) (bool, error)

// stepFor is how long an answer is used again: a rule asks it of every
// record it looks at.
const stepFor = 5 * time.Second

type stepAnswer struct {
	has bool
	at  time.Time
}

type steps struct {
	ask SecondStep
	mu  sync.Mutex
	had map[uint64]stepAnswer
}

var secondStep atomic.Pointer[steps]

// SetSecondStep sets who answers HasSecondStep (forge 83b-1; identity does,
// with its rule about secrets); nil asks nobody for one.
func SetSecondStep(f SecondStep) {
	if f == nil {
		secondStep.Store(nil)
		return
	}
	secondStep.Store(&steps{ask: f, had: map[uint64]stepAnswer{}})
}

// HasSecondStep tells whether a person signs in with a second step, for
// what is shown only to those who do (row rules' principal.secondStep(),
// forge 83b-1: the lines of a bank account). A server that asks nobody for
// one says yes, as do principals that are no person; when it cannot be read,
// no. Always no for a guest (forge 83d-1), whose sign-in is a code sent by
// mail and nothing more, whatever the server asks of members. An answer is a
// few seconds old at most.
func HasSecondStep(ctx context.Context, p features.Principal) bool {
	if p.Guest {
		return false
	}
	s := secondStep.Load()
	if s == nil || p.Kind != features.PrincipalUser {
		return true
	}
	s.mu.Lock()
	a, ok := s.had[p.UserID]
	s.mu.Unlock()
	if ok && time.Since(a.at) < stepFor {
		return a.has
	}
	has, err := s.ask(ctx, p)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.had) > 10000 {
		clear(s.had)
	}
	s.had[p.UserID] = stepAnswer{has, time.Now()}
	return has
}
