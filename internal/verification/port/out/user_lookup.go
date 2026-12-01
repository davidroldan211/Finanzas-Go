package out

import (
	"context"

	"finanzas-api/internal/verification/domain"
)

// UserLookup lee, en solo lectura, el usuario dueño de un correo. Excluye a
// los usuarios eliminados. verification nunca escribe la tabla users.
type UserLookup interface {
	// FindByEmail devuelve domain.ErrUserNotFound si no hay un usuario
	// vigente con ese correo.
	FindByEmail(ctx context.Context, email string) (*domain.Target, error)
}
