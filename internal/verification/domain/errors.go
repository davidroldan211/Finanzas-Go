package domain

import "errors"

var (
	// ErrEmailRequired indica que la petición no trae email.
	ErrEmailRequired = errors.New("email is required")

	// ErrInvalidCode es la única falla de confirmación que ve el cliente.
	// Cubre a propósito correo desconocido, correo ya verificado, código
	// inexistente, vencido, usado, agotado, mal formado o incorrecto: todos
	// responden igual para no revelar qué correos existen ni en qué estado
	// están (A5).
	ErrInvalidCode = errors.New("invalid verification code")

	// Sentinelas internas: la aplicación las traduce a ErrInvalidCode o a
	// una respuesta silenciosa; nunca llegan al cliente.

	// ErrResendTooSoon indica que todavía no pasó el cooldown de reenvío.
	ErrResendTooSoon = errors.New("verification code resent too soon")
	// ErrVerificationNotFound indica que el usuario no tiene código para
	// ese propósito.
	ErrVerificationNotFound = errors.New("verification not found")
	// ErrAttemptsExhausted indica que el código ya usó todos sus intentos.
	ErrAttemptsExhausted = errors.New("verification attempts exhausted")
	// ErrCodeAlreadyUsed indica que otra petición usó el código primero.
	ErrCodeAlreadyUsed = errors.New("verification code already used")
	// ErrUserNotFound indica que no hay un usuario vigente con ese correo.
	ErrUserNotFound = errors.New("user not found")
)
