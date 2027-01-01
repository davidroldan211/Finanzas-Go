package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// sessionTokenBytes es el tamaño del token: 256 bits de azar.
const sessionTokenBytes = 32

// SessionTokens genera los tokens de sesión y los convierte en el hash que
// se persiste (SPEC 04, C1). No guarda ningún secreto.
//
// SHA-256 sin sal ni clave basta porque el token no lo elige una persona:
// con 256 bits de azar no se puede adivinar a partir del hash. Por eso no
// sirve para contraseñas (BcryptHasher) ni para los códigos de 6 dígitos
// (HMACCodeGenerator).
type SessionTokens struct{}

// NewSessionTokens construye el generador.
func NewSessionTokens() *SessionTokens { return &SessionTokens{} }

// Generate devuelve un token nuevo en base64url, sin relleno.
func (*SessionTokens) Generate() (string, error) {
	b := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Hash devuelve el SHA-256 del token en hexadecimal.
func (*SessionTokens) Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
