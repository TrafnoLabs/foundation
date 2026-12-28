package totp

import (
	"testing"
	"time"
)

// RFC 6238's test vectors for SHA-1, of eight digits.
func TestVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "94287082", 1111111109: "07081804", 1111111111: "14050471", 1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130"} {
		if got := code(secret, StepAt(time.Unix(at, 0)), 8); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
		key := encoding.EncodeToString(secret)
		if got, err := Code(key, StepAt(time.Unix(at, 0))); err != nil || got != want[2:] {
			t.Errorf("six digits at %d: %s, %v, want %s", at, got, err, want[2:])
		}
	}
}

func TestCheck(t *testing.T) {
	key, err := NewKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("a key of 160 bits: %q, %v", key, err)
	}
	now := time.Unix(1_800_000_000, 0)
	code, _ := Code(key, StepAt(now))
	for off, want := range map[time.Duration]bool{0: true, 30 * time.Second: true, -30 * time.Second: true, 90 * time.Second: false, -90 * time.Second: false} {
		if _, ok := Check(key, code, now.Add(off), 0); ok != want {
			t.Errorf("a clock %v off: %v, want %v", off, ok, want)
		}
	}
	step, ok := Check(key, code[:3]+" "+code[3:], now, 0)
	if !ok {
		t.Fatal("a code typed as the app shows it, with a space, is refused")
	}
	if _, ok := Check(key, code, now, step); ok {
		t.Error("a code works twice")
	}
	if _, ok := Check("", "", now, 0); ok {
		t.Error("no key and no code pass")
	}
}

func TestURI(t *testing.T) {
	if got, want := URI("Axiom", "dana@example.com", "ABC"), "otpauth://totp/Axiom:dana@example.com?issuer=Axiom&secret=ABC"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
