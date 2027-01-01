package domain

import "errors"

var (
	// ErrUserNotFound indica que no existe un usuario con el ID o email dados.
	ErrUserNotFound = errors.New("user not found")
	// ErrEmailTaken indica que el email ya está en uso por otro usuario.
	ErrEmailTaken = errors.New("email already in use")
	// ErrInvalidUserID indica que el ID de usuario es inválido (nulo/vacío).
	ErrInvalidUserID = errors.New("invalid user id")
	// ErrForbidden indica que quien ejecuta la operación no tiene permiso
	// para el cambio pedido (p.ej. un usuario que intenta cambiar su rol).
	ErrForbidden = errors.New("forbidden")
	// ErrNotOwner indica que el actor puede ver el recurso, pero solo su
	// dueño puede cambiarlo (SPEC 07).
	ErrNotOwner = errors.New("only the owner can change this resource")
	// ErrInvalidPassword indica que la contraseña actual no es correcta al
	// pedir un cambio de correo (SPEC 03).
	ErrInvalidPassword = errors.New("invalid current password")
	// ErrEmailChangeTooSoon indica que todavía no pasó la espera mínima
	// entre dos códigos de cambio de correo.
	ErrEmailChangeTooSoon = errors.New("email change requested too soon")
	// ErrInvalidEmailCode es la única falla al confirmar un cambio de
	// correo. Cubre cualquier problema con el código y también un correo que
	// otro usuario ocupó entretanto: no se distinguen (A5).
	ErrInvalidEmailCode = errors.New("invalid email change code")
	// ErrInvalidResetCode es la única falla de código o de usuario al
	// recuperar la contraseña (SPEC 06): no se distinguen (A5).
	ErrInvalidResetCode = errors.New("invalid password reset code")
	// ErrPasswordResetTooSoon indica que todavía no pasó la espera mínima
	// entre dos códigos de recuperación. Es interno: nunca llega al cliente,
	// porque revelaría que el correo existe.
	ErrPasswordResetTooSoon = errors.New("password reset requested too soon")
)

// ValidationError agrupa errores de campo. Los adaptadores de entrada la
// traducen a una respuesta 422 con el mapa de campos completo.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "invalid user data" }
