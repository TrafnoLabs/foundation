package signup

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/nats-io/nats.go/jetstream"
)

// What holds a place.
const (
	PlaceOffered = "offered" // given by hand, waiting for the person
	PlaceCard    = "card"    // somebody is giving their card
	PlaceRunning = "running" // a trial
)

const (
	placesBucket = "signup_places"
	placesKey    = "all"
	// cardTime is how long a place is held for somebody giving a card: longer
	// than Stripe's form is open (formTime).
	cardTime = 45 * time.Minute
	// tries is how often a change is made again when another process was
	// first; each lost round lets one other through.
	tries = 200
)

// Place is one of the trials that may run at once.
type Place struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Bundle string `json:"bundle"` // empty: they choose
	// Until is when it comes free by itself. A place offered and now held
	// for a card goes back to being offered until OfferUntil.
	Until      time.Time `json:"until"`
	OfferUntil time.Time `json:"offerUntil,omitzero"`
	At         time.Time `json:"at"`           // when it was taken or given
	By         string    `json:"by,omitempty"` // who gave it
	SignUp     string    `json:"signUp,omitempty"`
	Tenant     string    `json:"tenant,omitempty"`
	Mailed     bool      `json:"mailed,omitempty"`
}

// book is every place, kept under one key so that the last is never given
// twice, whoever asks in whichever process.
type book struct {
	Places []Place `json:"places"`
}

// prune leaves out what ran out.
func (b *book) prune(now time.Time) {
	kept := []Place{}
	for _, p := range b.Places {
		if !now.Before(p.Until) {
			if p.Kind != PlaceCard || !now.Before(p.OfferUntil) {
				continue
			}
			p.Kind, p.Until, p.OfferUntil, p.SignUp = PlaceOffered, p.OfferUntil, time.Time{}, ""
		}
		kept = append(kept, p)
	}
	b.Places = kept
}

func (b *book) find(ok func(Place) bool) *Place {
	if i := slices.IndexFunc(b.Places, ok); i >= 0 {
		return &b.Places[i]
	}
	return nil
}

// Places are the trials' places, in the services account's JetStream.
type Places struct {
	JetStream jetstream.JetStream
	Now       func() time.Time
	Watch     *keywatch.Watch
}

func (p Places) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func (p Places) bucket(ctx context.Context) (jetstream.KeyValue, error) {
	return guest.KV(ctx, p.JetStream, placesBucket, "Places in Axiom's free trial: who was offered one, who is giving a card, whose trial runs (forge 88k-2)", 0)
}

func (p Places) read(ctx context.Context) (jetstream.KeyValue, book, uint64, error) {
	var b book
	kv, err := p.bucket(ctx)
	if err != nil {
		return nil, b, 0, err
	}
	e, err := kv.Get(ctx, placesKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return kv, b, 0, nil
	}
	if err != nil {
		return nil, b, 0, err
	}
	if err := json.Unmarshal(e.Value(), &b); err != nil {
		return nil, b, 0, err
	}
	b.prune(p.now())
	return kv, b, e.Revision(), nil
}

// All are the places held now.
func (p Places) All(ctx context.Context) ([]Place, error) {
	_, b, _, err := p.read(ctx)
	return b.Places, err
}

// change commits what do makes of the book, again from the start when
// another was first. An error of do changes nothing.
func (p Places) change(ctx context.Context, do func(b *book) error) error {
	for range tries {
		kv, b, rev, err := p.read(ctx)
		if err != nil {
			return err
		}
		if err := do(&b); err != nil {
			return err
		}
		raw, _ := json.Marshal(b)
		if rev == 0 {
			_, err = kv.Create(ctx, placesKey, raw)
		} else {
			_, err = kv.Update(ctx, placesKey, raw, rev)
		}
		var api *jetstream.APIError
		switch {
		case err == nil:
			return nil
		case errors.Is(err, jetstream.ErrKeyExists), errors.As(err, &api) && api.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence:
			continue
		}
		return err
	}
	return refuse("busy", "too many are asking at once; try again in a moment")
}

// ErrNoPlace is that every place is taken, or others wait for the next.
var ErrNoPlace = errors.New("no place in the trial is free")

// Give offers a place to somebody, whatever the number of places: whoever
// gives it by hand has counted. One they have already is kept longer.
func (p Places) Give(ctx context.Context, email, name, bundle, by string, until time.Time) (Place, error) {
	var out Place
	box := Mailbox(email)
	err := p.change(ctx, func(b *book) error {
		if had := b.find(func(x Place) bool { return Mailbox(x.Email) == box }); had != nil {
			switch had.Kind {
			case PlaceRunning:
				return refuse("trial_running", "%s has a trial already", email)
			case PlaceCard:
				had.OfferUntil = until
			default:
				had.Until = until
			}
			had.Email, had.By = email, by
			if name != "" {
				had.Name = name
			}
			if bundle != "" {
				had.Bundle = bundle
			}
			out = *had
			return nil
		}
		out = Place{ID: strconv.FormatUint(features.NewTSID(), 10), Kind: PlaceOffered, Email: email, Name: name, Bundle: bundle, Until: until, At: p.now(), By: by}
		b.Places = append(b.Places, out)
		return nil
	})
	return out, err
}

// Mailed notes that the offer's link was sent.
func (p Places) Mailed(ctx context.Context, id string) error {
	return p.change(ctx, func(b *book) error {
		if x := b.find(func(x Place) bool { return x.ID == id }); x != nil {
			x.Mailed = true
		}
		return nil
	})
}

// TakeBack frees a place whose trial has not begun.
func (p Places) TakeBack(ctx context.Context, id string) (Place, error) {
	var out Place
	err := p.change(ctx, func(b *book) error {
		x := b.find(func(x Place) bool { return x.ID == id })
		switch {
		case x == nil:
			return refuse("no_place", "that place is free already")
		case x.Kind == PlaceRunning:
			return refuse("trial_running", "%s is in their trial: end it with the subscription", x.Email)
		}
		out = *x
		b.Places = slices.DeleteFunc(b.Places, func(x Place) bool { return x.ID == id })
		return nil
	})
	return out, err
}

// Hold keeps a place for a sign-up while its card is given: the one it has
// already, else the one its person was offered, else a free one when free
// says how many there may be and nobody waits (0 for none).
func (p Places) Hold(ctx context.Context, signUp, email, name, bundle string, free int) (Place, error) {
	var out Place
	box, now := Mailbox(email), p.now()
	err := p.change(ctx, func(b *book) error {
		if x := b.find(func(x Place) bool { return Mailbox(x.Email) == box }); x != nil {
			switch x.Kind {
			case PlaceRunning:
				return refuse("trial_running", "there is a trial for this address already")
			case PlaceOffered:
				x.OfferUntil = x.Until
			}
			// another of their own windows gives way
			x.Kind, x.SignUp, x.Bundle, x.Until = PlaceCard, signUp, bundle, now.Add(cardTime)
			out = *x
			return nil
		}
		if len(b.Places) >= free {
			return ErrNoPlace
		}
		out = Place{ID: strconv.FormatUint(features.NewTSID(), 10), Kind: PlaceCard, Email: email, Name: name, Bundle: bundle, Until: now.Add(cardTime), At: now, SignUp: signUp}
		b.Places = append(b.Places, out)
		return nil
	})
	return out, err
}

// Release lets go of a sign-up's place: it goes back to being offered while
// its offer lasts.
func (p Places) Release(ctx context.Context, signUp string) error {
	return p.change(ctx, func(b *book) error {
		if x := b.find(func(x Place) bool { return x.SignUp == signUp }); x != nil {
			x.Kind, x.Until, x.Tenant = PlaceCard, p.now(), ""
			b.prune(p.now())
		}
		return nil
	})
}

// Run turns a sign-up's place into its trial's, until it ends. One that ran
// out meanwhile is taken all the same: the card was given in time.
func (p Places) Run(ctx context.Context, signUp, email, name, bundle, tenant string, until time.Time) error {
	return p.change(ctx, func(b *book) error {
		x := b.find(func(x Place) bool { return x.SignUp == signUp })
		if x == nil {
			b.Places = append(b.Places, Place{ID: strconv.FormatUint(features.NewTSID(), 10), Email: email, Name: name, Bundle: bundle, At: p.now(), SignUp: signUp})
			x = &b.Places[len(b.Places)-1]
		}
		x.Kind, x.Tenant, x.Until = PlaceRunning, tenant, until
		return nil
	})
}

// Paid frees the places of the tenants whose trial became a subscription
// before its end (forge 88k-5c).
func (p Places) Paid(ctx context.Context, tenants []uint64) error {
	return p.change(ctx, func(b *book) error {
		b.Places = slices.DeleteFunc(b.Places, func(x Place) bool {
			id, _ := strconv.ParseUint(x.Tenant, 10, 64)
			return x.Kind == PlaceRunning && id != 0 && slices.Contains(tenants, id)
		})
		return nil
	})
}

// Forget takes whoever has this address out of the places, when they deleted
// their account (forge 88k-9): what has not begun goes, and a trial that runs
// keeps its place without a name.
func (p Places) Forget(ctx context.Context, email string) error {
	if there, err := p.Knows(ctx, email); err != nil || !there {
		return err
	}
	return p.change(ctx, func(b *book) error {
		b.Places = slices.DeleteFunc(b.Places, func(x Place) bool { return x.Kind != PlaceRunning && strings.EqualFold(x.Email, email) })
		for i, x := range b.Places {
			if strings.EqualFold(x.Email, email) {
				b.Places[i].Email, b.Places[i].Name = "", identity.DeletedName
			}
		}
		return nil
	})
}

// Knows tells whether a place holds the address.
func (p Places) Knows(ctx context.Context, email string) (bool, error) {
	all, err := p.All(ctx)
	return email != "" && slices.ContainsFunc(all, func(x Place) bool { return strings.EqualFold(x.Email, email) }), err
}

// Offered is the place of an offer, held for a card or not.
func (p Places) Offered(ctx context.Context, id string) (Place, bool, error) {
	all, err := p.All(ctx)
	if err != nil {
		return Place{}, false, err
	}
	for _, x := range all {
		if x.ID == id && x.Kind != PlaceRunning {
			return x, true, nil
		}
	}
	return Place{}, false, nil
}

// googles are the domains whose mailboxes ignore dots.
var googles = []string{"gmail.com", "googlemail.com"}

// Mailbox is the mailbox behind an address, as far as its form tells: in
// lower case, without a +tag, and at Google without dots.
func Mailbox(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return email
	}
	local, _, _ = strings.Cut(local, "+")
	if slices.Contains(googles, domain) {
		local, domain = strings.ReplaceAll(local, ".", ""), googles[0]
	}
	return local + "@" + domain
}

func refuse(code, format string, a ...any) error { return log.Code(code).Errorf(format, a...) }
