package out

import "context"

// EmailSender envía los códigos al correo del usuario. Cada método usa el
// texto propio de su caso. Es el único lugar por donde un código en claro
// sale de la aplicación.
type EmailSender interface {
	SendVerificationCode(ctx context.Context, to, code string) error
	// SendPasswordResetCode envía el código para poner una contraseña nueva
	// (SPEC 06).
	SendPasswordResetCode(ctx context.Context, to, code string) error
}
