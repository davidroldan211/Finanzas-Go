package domain

import "errors"

var (
	// ErrUserNotFound lo devuelve out.UserFinder cuando no hay usuario con
	// ese email. Es interno: Login lo convierte en ErrInvalidCredentials y
	// nunca llega al cliente.
	ErrUserNotFound = errors.New("user not found")
	// ErrInvalidCredentials cubre tanto email desconocido como password
	// incorrecta: deliberadamente indistinguibles, defensa contra
	// enumeración de usuarios.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUserInactive indica que las credenciales son correctas pero el
	// usuario no puede autenticarse (inactivo o borrado).
	ErrUserInactive = errors.New("user inactive")
	// ErrEmailNotVerified indica que la contraseña es correcta pero el
	// usuario todavía no confirmó su correo (SPEC 02). Solo se devuelve
	// después de validar la contraseña: quien la recibe ya demostró
	// conocerla, así que no revela si el correo existe.
	ErrEmailNotVerified = errors.New("email not verified")
	// ErrInvalidToken cubre un token desconocido, de una sesión cerrada o
	// vencida, y de un usuario inactivo o eliminado. No se distinguen.
	ErrInvalidToken = errors.New("invalid token")
	// ErrSessionNotFound lo devuelve el repositorio cuando ninguna sesión
	// tiene ese token. Es interno: se convierte en ErrInvalidToken y nunca
	// llega al cliente.
	ErrSessionNotFound = errors.New("session not found")
)
