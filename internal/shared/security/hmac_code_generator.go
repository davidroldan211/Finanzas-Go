package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"

	"github.com/google/uuid"
)

// MinCodeKeyBytes es el largo mínimo de VERIFICATION_CODE_KEY: 32 bytes,
// el tamaño del bloque de salida de SHA-256.
const MinCodeKeyBytes = 32

// codeSpace es la cantidad de códigos posibles de 6 dígitos (10^6).
var codeSpace = big.NewInt(1_000_000)

// ErrCodeKeyTooShort indica que la clave del generador es demasiado corta.
var ErrCodeKeyTooShort = fmt.Errorf("la clave de códigos debe tener al menos %d bytes", MinCodeKeyBytes)

// HMACCodeGenerator implementa verification/port/out.CodeGenerator (SPEC 02).
// Genera códigos de 6 dígitos con crypto/rand y los guarda como
// hex(HMAC-SHA256(key, userID ":" code)). Incluir el userID impide que un
// hash sirva para otro usuario; la clave impide probar el millón de códigos
// fuera de línea si se filtra la base de datos. Guarda la clave: el núcleo
// de verification nunca la conoce.
type HMACCodeGenerator struct {
	key []byte
}

// NewHMACCodeGenerator devuelve ErrCodeKeyTooShort si key tiene menos de
// MinCodeKeyBytes bytes. No hay clave por defecto.
func NewHMACCodeGenerator(key string) (*HMACCodeGenerator, error) {
	if len(key) < MinCodeKeyBytes {
		return nil, ErrCodeKeyTooShort
	}
	return &HMACCodeGenerator{key: []byte(key)}, nil
}

// Generate devuelve un código uniforme entre "000000" y "999999".
func (g *HMACCodeGenerator) Generate() (string, error) {
	n, err := rand.Int(rand.Reader, codeSpace)
	if err != nil {
		return "", errors.Join(errors.New("security: generate code"), err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// Hash devuelve el hash que se persiste en lugar del código.
func (g *HMACCodeGenerator) Hash(userID uuid.UUID, code string) string {
	mac := hmac.New(sha256.New, g.key)
	mac.Write([]byte(userID.String() + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// Matches compara en tiempo constante el hash de code con hash.
func (g *HMACCodeGenerator) Matches(userID uuid.UUID, code, hash string) bool {
	return hmac.Equal([]byte(g.Hash(userID, code)), []byte(hash))
}
