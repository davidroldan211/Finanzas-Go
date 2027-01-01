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
	// ErrInvalidToken cubre token malformado, firma inválida o expirado.
	ErrInvalidToken = errors.New("invalid token")
)
