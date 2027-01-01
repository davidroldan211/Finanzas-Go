package domain

import "github.com/google/uuid"

// Credentials es la proyección de solo lectura que auth necesita para
// autenticar a un usuario. No es la entidad users/domain.User: es una
// vista propia de auth sobre la misma tabla, de 6 columnas.
type Credentials struct {
	UserID       uuid.UUID
	Email        string
	PasswordHash string
	Role         string
	Active       bool
	// EmailVerified indica si el usuario confirmó su correo (SPEC 02).
	EmailVerified bool
}
