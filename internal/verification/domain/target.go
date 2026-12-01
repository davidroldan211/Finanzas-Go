package domain

import "github.com/google/uuid"

// Target es lo que verification necesita saber del usuario dueño de un
// correo. Es una proyección read-only de la tabla users (propiedad del
// módulo users); verification nunca escribe esa tabla.
type Target struct {
	UserID   uuid.UUID
	Email    string
	Verified bool // users.email_verified_at IS NOT NULL
}
