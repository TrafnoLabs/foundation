// Package passkey reads what a browser says of passkeys and security keys
// (forge 88l-5, documentation/MultiTenant.md › Two-factor sign-in): the
// questions a page asks an authenticator, and whether the answers are
// right. It keeps nothing; features/identity/factors does.
package passkey

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

var log = logging.In("identity").Tags("passkey")

var (
	// ErrWrong is an answer that does not prove who gave it: another
	// host's, another question's, or a bad signature.
	ErrWrong = errors.New("the passkey's answer is not right")
	// ErrNoHost is a server that is not told its public address.
	ErrNoHost = errors.New("passkeys need the server's public address")
)

var publicURL atomic.Pointer[func() string]

// SetPublicURL sets where the server's own public address is read from
// (the wiring), whose host passkeys belong to. It is never taken from a
// request. Without one passkeys work on this computer alone (localhost).
func SetPublicURL(f func() string) { publicURL.Store(&f) }

// Host is the host passkeys belong to.
func Host() string {
	at := ""
	if f := publicURL.Load(); f != nil {
		at = strings.TrimSpace((*f)())
	}
	if at == "" {
		return "localhost"
	}
	u, err := url.Parse(at)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// site is the relying party: the host, over https. On localhost, where a
// browser takes any port to be secure, origin is taken when it is there.
func site(origin string) (*webauthn.WebAuthn, error) {
	host := Host()
	if host == "" || net.ParseIP(host) != nil { // an address cannot have passkeys
		return nil, ErrNoHost
	}
	origins := []string{"https://" + host}
	if f := publicURL.Load(); f != nil {
		if u, err := url.Parse(strings.TrimSpace((*f)())); err == nil && u.Scheme == "https" && u.Port() != "" {
			origins = append(origins, "https://"+u.Host)
		}
	}
	if u, err := url.Parse(origin); host == "localhost" && err == nil && u.Hostname() == "localhost" {
		origins = append(origins, u.Scheme+"://"+u.Host)
	}
	return webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "Axiom", RPOrigins: origins, AttestationPreference: protocol.PreferNoAttestation})
}

// Person is somebody and the passkeys they have, each as Made gave it.
type Person struct {
	ID   uint64
	Name string
	Keys []string
}

type user struct {
	Person
	keys []webauthn.Credential
}

func (u user) WebAuthnID() []byte                         { return []byte(strconv.FormatUint(u.ID, 10)) }
func (u user) WebAuthnName() string                       { return u.Name }
func (u user) WebAuthnDisplayName() string                { return u.Name }
func (u user) WebAuthnCredentials() []webauthn.Credential { return u.keys }

func userOf(p Person) (user, error) {
	u := user{Person: p}
	for _, k := range p.Keys {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(k), &c); err != nil {
			return u, log.Wrap(err)
		}
		u.keys = append(u.keys, c)
	}
	return u, nil
}

// Question is what the page hands to the browser (Options, JSON) and what
// the server needs to check the answer (Expect, which the page must not
// change).
type Question struct {
	Options json.RawMessage
	Expect  json.RawMessage
}

func question(options, expect any) (q Question, err error) {
	if q.Options, err = json.Marshal(options); err != nil {
		return q, err
	}
	q.Expect, err = json.Marshal(expect)
	return q, err
}

// AskNew asks for a new passkey of p, not on a device that has one of
// theirs already.
func AskNew(origin string, p Person) (Question, error) {
	w, err := site(origin)
	if err != nil {
		return Question{}, err
	}
	u, err := userOf(p)
	if err != nil {
		return Question{}, err
	}
	has := make([]protocol.CredentialDescriptor, len(u.keys))
	for i, k := range u.keys {
		has[i] = k.Descriptor()
	}
	options, expect, err := w.BeginRegistration(u, webauthn.WithExclusions(has), webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
		ResidentKey: protocol.ResidentKeyRequirementPreferred, UserVerification: protocol.VerificationPreferred,
	}))
	if err != nil {
		return Question{}, log.Wrap(err)
	}
	return question(options.Response, expect)
}

// Key is a passkey as it is kept: ID finds it, and Record is what later
// answers are checked with. It holds no secret.
type Key struct {
	ID     string
	Record string
	// Synced: other devices of the person have it too.
	Synced bool
}

func keyOf(c *webauthn.Credential) (Key, error) {
	record, err := json.Marshal(c)
	return Key{ID: protocol.URLEncodedBase64(c.ID).String(), Record: string(record), Synced: c.Flags.BackupState}, err
}

// Made checks the browser's answer to AskNew.
func Made(origin string, p Person, expect, answer json.RawMessage) (Key, error) {
	w, session, err := open(origin, expect)
	if err != nil {
		return Key{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return Key{}, wrong(err)
	}
	c, err := w.CreateCredential(user{Person: p}, session, parsed)
	if err != nil {
		return Key{}, wrong(err)
	}
	return keyOf(c)
}

// Ask asks p for one of their passkeys, as a second step beside something
// else that was proved.
func Ask(origin string, p Person) (Question, error) {
	w, err := site(origin)
	if err != nil {
		return Question{}, err
	}
	u, err := userOf(p)
	if err != nil {
		return Question{}, err
	}
	options, expect, err := w.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return Question{}, log.Wrap(err)
	}
	return question(options.Response, expect)
}

// AskAnyone asks whoever is there for a passkey in place of their name and
// password, so the device must check that it is them.
func AskAnyone(origin string) (Question, error) {
	w, err := site(origin)
	if err != nil {
		return Question{}, err
	}
	options, expect, err := w.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return Question{}, log.Wrap(err)
	}
	return question(options.Response, expect)
}

// Given is a right answer: whose, and the key as it is to be kept now.
type Given struct {
	Person uint64
	Key    Key
	// Copied: the key's count went back, as a copy's would. Keys that are
	// synced do not count.
	Copied bool
}

// Check checks the answer to Ask, by p.
func Check(origin string, p Person, expect, answer json.RawMessage) (Given, error) {
	w, session, err := open(origin, expect)
	if err != nil {
		return Given{}, err
	}
	u, err := userOf(p)
	if err != nil {
		return Given{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return Given{}, wrong(err)
	}
	c, err := w.ValidateLogin(u, session, parsed)
	if err != nil {
		return Given{}, wrong(err)
	}
	return given(p.ID, c)
}

// CheckAnyone checks the answer to AskAnyone; find gives the person of an
// id with their passkeys.
func CheckAnyone(origin string, expect, answer json.RawMessage, find func(id uint64) (Person, error)) (Given, error) {
	w, session, err := open(origin, expect)
	if err != nil {
		return Given{}, err
	}
	if session.UserVerification != protocol.VerificationRequired {
		return Given{}, wrong(errors.New("the question did not ask the device to check the person"))
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return Given{}, wrong(err)
	}
	u, c, err := w.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		id, err := strconv.ParseUint(string(handle), 10, 64)
		if err != nil {
			return nil, err
		}
		p, err := find(id)
		if err != nil {
			return nil, err
		}
		return userOf(p)
	}, session, parsed)
	if err != nil {
		return Given{}, wrong(err)
	}
	return given(u.(user).ID, c)
}

func given(person uint64, c *webauthn.Credential) (Given, error) {
	out := Given{Person: person, Copied: c.Authenticator.CloneWarning}
	c.Authenticator.CloneWarning = false
	var err error
	out.Key, err = keyOf(c)
	return out, err
}

func open(origin string, expect json.RawMessage) (*webauthn.WebAuthn, webauthn.SessionData, error) {
	var session webauthn.SessionData
	w, err := site(origin)
	if err == nil {
		err = json.Unmarshal(expect, &session)
	}
	return w, session, err
}

func wrong(err error) error {
	return log.With("reason", reason(err)).Wrap(errors.Join(ErrWrong, err))
}

// reason is the library's own account of a refusal.
func reason(err error) string {
	var e *protocol.Error
	if errors.As(err, &e) {
		return e.Details + " " + e.DevInfo
	}
	return err.Error()
}
