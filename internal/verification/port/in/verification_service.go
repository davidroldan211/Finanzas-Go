package in

import (
	"context"

	"github.com/google/uuid"
)

// VerificationService es el puerto de entrada del módulo verification
// (SPEC 02): iniciar, reenviar y confirmar el código de verificación de
// correo.
type VerificationService interface {
	// Start genera y envía el primer código. Lo llama el registro (users)
	// solo después de guardar un usuario nuevo, a través de su propio
	// puerto de salida; no tiene ruta HTTP.
	Start(ctx context.Context, userID uuid.UUID, email string) error
	// Resend envía un código nuevo y anula el anterior. Devuelve nil, sin
	// enviar nada, para un correo desconocido, ya verificado o en cooldown:
	// el llamador no puede distinguir esos casos (A5).
	Resend(ctx context.Context, email string) error
	// Confirm valida el código y marca el correo como verificado. Ante
	// cualquier falla de negocio devuelve domain.ErrInvalidCode, sin decir
	// cuál fue.
	Confirm(ctx context.Context, email, code string) error
}
