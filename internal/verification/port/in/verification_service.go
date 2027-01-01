package in

import (
	"context"

	"github.com/google/uuid"
)

// VerificationService es el puerto de entrada del módulo verification
// (SPEC 02 y SPEC 03): los códigos que demuestran que un correo es del
// usuario, al registrarse y al cambiar de correo.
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

	// StartEmailChange guarda un código para el correo pendiente newEmail y
	// lo envía solo si deliver es true. Con deliver en false el código se
	// guarda igual, para que el cooldown no delate qué correos están
	// ocupados (SPEC 03, C5). Devuelve domain.ErrResendTooSoon si no pasó
	// el cooldown. Lo llama users después de autorizar; no tiene ruta HTTP.
	StartEmailChange(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error
	// ConfirmEmailChange valida el código, lo marca como usado y devuelve
	// el correo que quedó demostrado: el que se guardó con el código. Ante
	// cualquier falla de negocio devuelve domain.ErrInvalidCode. Lo llama
	// users, que es quien escribe el correo; no tiene ruta HTTP.
	ConfirmEmailChange(ctx context.Context, userID uuid.UUID, code string) (string, error)
}
