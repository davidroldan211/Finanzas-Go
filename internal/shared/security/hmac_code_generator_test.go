package security

import (
	"errors"
	"regexp"
	"testing"

	"github.com/google/uuid"
)

// Claves de prueba armadas en tiempo de ejecución: ninguna es un secreto real.
var (
	keyA = string(make([]byte, MinCodeKeyBytes))
	keyB = keyA[:MinCodeKeyBytes-1] + "b"
)

func newGenerator(t *testing.T, key string) *HMACCodeGenerator {
	t.Helper()
	g, err := NewHMACCodeGenerator(key)
	if err != nil {
		t.Fatalf("NewHMACCodeGenerator returned error: %v", err)
	}
	return g
}

func TestNewHMACCodeGenerator_RejectsShortKey(t *testing.T) {
	for _, n := range []int{0, MinCodeKeyBytes - 1} {
		if _, err := NewHMACCodeGenerator(string(make([]byte, n))); !errors.Is(err, ErrCodeKeyTooShort) {
			t.Fatalf("key of %d bytes: expected ErrCodeKeyTooShort, got %v", n, err)
		}
	}
	if _, err := NewHMACCodeGenerator(keyA); err != nil {
		t.Fatalf("key of %d bytes should be accepted, got %v", MinCodeKeyBytes, err)
	}
}

func TestGenerate_AlwaysSixDigits(t *testing.T) {
	g := newGenerator(t, keyA)
	sixDigits := regexp.MustCompile(`^[0-9]{6}$`)
	seen := map[string]struct{}{}

	for i := 0; i < 1000; i++ {
		code, err := g.Generate()
		if err != nil {
			t.Fatalf("Generate returned error: %v", err)
		}
		if !sixDigits.MatchString(code) {
			t.Fatalf("expected 6 digits, got %q", code)
		}
		seen[code] = struct{}{}
	}
	// Con 10^6 valores posibles, 1.000 extracciones casi nunca repiten
	// muchos; un generador roto (constante o con poco rango) sí.
	if len(seen) < 990 {
		t.Fatalf("expected ~1000 distinct codes, got %d", len(seen))
	}
}

func TestHash_DeterministicAndBoundToUserAndKey(t *testing.T) {
	g := newGenerator(t, keyA)
	other := newGenerator(t, keyB)
	user, otherUser := uuid.New(), uuid.New()

	h := g.Hash(user, "123456")
	if h != g.Hash(user, "123456") {
		t.Fatal("expected Hash to be deterministic")
	}
	if h == g.Hash(otherUser, "123456") {
		t.Fatal("expected a different hash for another userID")
	}
	if h == other.Hash(user, "123456") {
		t.Fatal("expected a different hash for another key")
	}
	if h == "123456" || len(h) != 64 {
		t.Fatalf("expected a 64-char hex HMAC, not the code, got %q", h)
	}
}

func TestMatches(t *testing.T) {
	g := newGenerator(t, keyA)
	user := uuid.New()
	h := g.Hash(user, "042042")

	if !g.Matches(user, "042042", h) {
		t.Fatal("expected Matches to accept the right code")
	}
	if g.Matches(user, "042043", h) {
		t.Fatal("expected Matches to reject another code")
	}
	if g.Matches(uuid.New(), "042042", h) {
		t.Fatal("expected Matches to reject another userID")
	}
	if g.Matches(user, "042042", "") {
		t.Fatal("expected Matches to reject an empty hash")
	}
}
