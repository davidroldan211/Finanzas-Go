package out

import (
	"context"

	"github.com/google/uuid"
)

// EmailConfirmer marca como verificado el correo de un usuario. Lo
// implementa el módulo users y lo conecta main: solo users escribe su tabla.
type EmailConfirmer interface {
	MarkEmailVerified(ctx context.Context, userID uuid.UUID) error
}
