package out

import "github.com/google/uuid"

// CodeGenerator genera códigos de verificación y los convierte en el hash
// que se persiste. El código en claro solo existe en memoria y en el correo.
type CodeGenerator interface {
	// Generate devuelve un código de domain.CodeDigits dígitos.
	Generate() (string, error)
	// Hash devuelve el hash de code ligado a userID.
	Hash(userID uuid.UUID, code string) string
	// Matches compara en tiempo constante el hash de code con hash.
	Matches(userID uuid.UUID, code, hash string) bool
}
