package http

import (
	"errors"
	nethttp "net/http"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/attempts"
)

// toAppError traduce errores de dominio a códigos HTTP. Un error no
// reconocido cae en httpx.Wrap: 500 genérico, sin filtrar el mensaje
// interno al cliente.
func toAppError(err error) *httpx.AppError {
	var limit *attempts.LimitError

	switch {
	case errors.As(err, &limit):
		return httpx.RateLimited(limit.RetryAfter).WithErr(err)
	case errors.Is(err, domain.ErrInvalidCredentials):
		return httpx.Unauthorized("Credenciales inválidas.").WithErr(err)
	case errors.Is(err, domain.ErrUserInactive):
		return httpx.Unauthorized("El usuario está inactivo.").WithErr(err)
	case errors.Is(err, domain.ErrEmailNotVerified):
		return httpx.New(nethttp.StatusForbidden, "email_not_verified", "Confirma tu correo para entrar.").WithErr(err)
	default:
		return httpx.Wrap(err)
	}
}
