package in

import (
	"context"

	"github.com/google/uuid"
)

// VerificationService es el puerto de entrada del módulo verification
// (SPEC 02, SPEC 03 y SPEC 06): los códigos que demuestran que un correo es
// del usuario, al registrarse, al cambiar de correo y al recuperar la
// contraseña.
type VerificationService interface {
	// Start genera y envía el primer código. Lo llama el registro (users)
	// solo después de guardar un usuario nuevo, a través de su propio
	// puerto de salida; no tiene ruta HTTP.
	Start(ctx context.Context, userID uuid.UUID, email string) error
	// Resend envía un código nuevo y anula el anterior. Devuelve nil, sin
	// enviar nada, para un correo desconocido, ya verificado o en cooldown:
	// el llamador no puede distinguir esos casos (A5). Con demasiados
	// pedidos devuelve *attempts.LimitError, también para un correo
	// desconocido (SPEC 05).
	Resend(ctx context.Context, cmd ResendCommand) error
	// Confirm valida el código y marca el correo como verificado. Ante
	// cualquier falla de negocio devuelve domain.ErrInvalidCode, sin decir
	// cuál fue. Con demasiados códigos incorrectos devuelve
	// *attempts.LimitError (SPEC 05).
	Confirm(ctx context.Context, cmd ConfirmCommand) error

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

	// StartPasswordReset guarda un código y lo envía. Devuelve
	// domain.ErrResendTooSoon si no pasó el cooldown. Lo llama users, que
	// aplica los topes de intentos; no tiene ruta HTTP.
	StartPasswordReset(ctx context.Context, userID uuid.UUID, email string) error
	// CheckPasswordReset cuenta un intento y valida el código sin gastarlo.
	// El código solo sirve para el correo al que se envió. Devuelve su ID, o
	// domain.ErrInvalidCode ante cualquier falla de negocio. Lo llama users;
	// no tiene ruta HTTP.
	CheckPasswordReset(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error)
	// SpendCode gasta un código ya validado. Si otra petición lo gastó
	// primero, devuelve domain.ErrInvalidCode. Lo llama users; no tiene ruta
	// HTTP.
	SpendCode(ctx context.Context, codeID uuid.UUID) error
}

// ResendCommand pide un código nuevo. ClientIP solo se usa para contar
// intentos (SPEC 05).
type ResendCommand struct {
	Email    string
	ClientIP string
}

// ConfirmCommand confirma un correo con su código. ClientIP solo se usa
// para contar intentos (SPEC 05).
type ConfirmCommand struct {
	Email    string
	Code     string
	ClientIP string
}
