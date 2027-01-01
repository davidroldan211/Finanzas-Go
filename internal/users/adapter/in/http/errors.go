package http

import (
	"errors"
	nethttp "net/http"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/domain"
)

// toAppError traduce errores de dominio a códigos HTTP concretos. Un error
// no reconocido cae en httpx.Wrap: 500 genérico, sin filtrar el mensaje
// interno al cliente.
func toAppError(err error) *httpx.AppError {
	var ve *domain.ValidationError

	var limit *attempts.LimitError

	switch {
	case errors.As(err, &limit):
		return httpx.RateLimited(limit.RetryAfter).WithErr(err)
	case errors.Is(err, domain.ErrUserNotFound):
		return httpx.NotFound("Usuario no encontrado.").WithErr(err)
	case errors.Is(err, domain.ErrForbidden):
		return httpx.Forbidden("Solo un administrador puede cambiar el rol o el estado de una cuenta.").WithErr(err)
	case errors.Is(err, domain.ErrNotOwner):
		return httpx.Forbidden("Solo el propio usuario puede cambiar sus preferencias.").WithErr(err)
	case errors.Is(err, domain.ErrInvalidPassword):
		// 403 y no 401: el cliente lo distingue de una sesión vencida.
		return httpx.New(nethttp.StatusForbidden, "invalid_password", "La contraseña actual no es correcta.").WithErr(err)
	case errors.Is(err, domain.ErrEmailChangeTooSoon):
		return httpx.TooManyRequests("Espera un minuto antes de pedir otro código.").WithErr(err)
	case errors.Is(err, domain.ErrInvalidEmailCode), errors.Is(err, domain.ErrInvalidResetCode):
		return httpx.New(nethttp.StatusBadRequest, "invalid_code", "El código no es válido o ya venció. Pide uno nuevo.").WithErr(err)
	case errors.Is(err, domain.ErrInvalidUserID):
		return httpx.BadRequest("ID de usuario inválido.").WithErr(err)
	case errors.As(err, &ve):
		return httpx.Validation(ve.Fields).WithErr(err)
	default:
		return httpx.Wrap(err)
	}
}
