package security

import (
	"encoding/base64"
	"testing"
)

func TestSessionTokens_Generate_32RandomBytes(t *testing.T) {
	st := NewSessionTokens()
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		token, err := st.Generate()
		if err != nil {
			t.Fatalf("Generate returned error: %v", err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) != 32 {
			t.Fatalf("expected 32 bytes in base64url, got %d bytes (%v)", len(raw), err)
		}
		if seen[token] {
			t.Fatal("Generate returned the same token twice")
		}
		seen[token] = true
	}
}

func TestSessionTokens_Hash(t *testing.T) {
	st := NewSessionTokens()

	// Vector conocido de SHA-256: cambiar el algoritmo cerraría todas las
	// sesiones abiertas.
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := st.Hash("abc"); got != want {
		t.Fatalf("expected hex(SHA-256), got %q", got)
	}

	a, err := st.Generate()
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.Generate()
	if err != nil {
		t.Fatal(err)
	}
	first, again := st.Hash(a), NewSessionTokens().Hash(a)
	if first != again {
		t.Fatal("Hash must be deterministic")
	}
	if first == a || first == st.Hash(b) {
		t.Fatal("Hash must differ from the token and between tokens")
	}
}
