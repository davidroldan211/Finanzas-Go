package out

import "context"

// EmailSender envía el código de verificación al correo del usuario. Es el
// único lugar por donde el código en claro sale de la aplicación.
type EmailSender interface {
	SendVerificationCode(ctx context.Context, to, code string) error
}
