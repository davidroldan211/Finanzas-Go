package out

import (
	"context"

	"github.com/google/uuid"
)

// EmailVerificationStarter inicia la verificación del correo de un usuario
// recién registrado (SPEC 02): genera y envía el código. Lo satisface tal
// cual verification/port/in.VerificationService, conectado en main; users
// no importa el módulo verification.
type EmailVerificationStarter interface {
	Start(ctx context.Context, userID uuid.UUID, email string) error
}
