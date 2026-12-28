// Package passkeytest is an authenticator for tests: a device that makes
// passkeys and answers with them as a browser does.
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

// Device holds one passkey of one person.
type Device struct {
	T      testing.TB
	Host   string // the page's host
	Origin string // the page's origin
	// Checks: it checks the person (a fingerprint, a PIN) before it answers.
	Checks bool
	Count  uint32

	id     []byte
	key    *ecdsa.PrivateKey
	handle string
}

var b64 = base64.RawURLEncoding

func (d *Device) clientData(kind, challenge string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": d.Origin, "crossOrigin": false})
	return raw
}

func (d *Device) authData(attested []byte) []byte {
	hash := sha256.Sum256([]byte(d.Host))
	flags := byte(1) // somebody touched it
	if d.Checks {
		flags |= 4
	}
	if attested != nil {
		flags |= 0x40
	}
	out := append(hash[:], flags)
	out = binary.BigEndian.AppendUint32(out, d.Count)
	return append(out, attested...)
}

// Make answers a question for a new passkey (navigator.credentials.create).
func (d *Device) Make(options json.RawMessage) json.RawMessage {
	d.T.Helper()
	var o struct {
		Challenge string
		User      struct{ ID string }
	}
	if err := json.Unmarshal(options, &o); err != nil {
		d.T.Fatal(err)
	}
	var err error
	if d.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		d.T.Fatal(err)
	}
	d.handle, d.id = o.User.ID, make([]byte, 16)
	_, _ = rand.Read(d.id)
	point, err := d.key.PublicKey.Bytes()
	if err != nil {
		d.T.Fatal(err)
	}
	cose, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		d.T.Fatal(err)
	}
	attested := make([]byte, 16) // no model
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(d.id)))
	attested = append(append(attested, d.id...), cose...)
	object, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": d.authData(attested)})
	if err != nil {
		d.T.Fatal(err)
	}
	return d.answer(map[string]any{"clientDataJSON": b64.EncodeToString(d.clientData("webauthn.create", o.Challenge)), "attestationObject": b64.EncodeToString(object)})
}

// Give answers a question with the passkey (navigator.credentials.get).
func (d *Device) Give(options json.RawMessage) json.RawMessage {
	d.T.Helper()
	var o struct{ Challenge string }
	if err := json.Unmarshal(options, &o); err != nil {
		d.T.Fatal(err)
	}
	client, data := d.clientData("webauthn.get", o.Challenge), d.authData(nil)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), hash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, d.key, digest[:])
	if err != nil {
		d.T.Fatal(err)
	}
	return d.answer(map[string]any{"clientDataJSON": b64.EncodeToString(client), "authenticatorData": b64.EncodeToString(data), "signature": b64.EncodeToString(sig), "userHandle": d.handle})
}

func (d *Device) answer(response map[string]any) json.RawMessage {
	id := b64.EncodeToString(d.id)
	raw, err := json.Marshal(map[string]any{"id": id, "rawId": id, "type": "public-key", "clientExtensionResults": map[string]any{}, "response": response})
	if err != nil {
		d.T.Fatal(err)
	}
	return raw
}
