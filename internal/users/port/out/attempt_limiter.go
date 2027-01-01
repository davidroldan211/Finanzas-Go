package out

import (
	"context"

	"finanzas-api/internal/shared/attempts"
)

// AttemptLimiter cuenta intentos contra los topes de SPEC 05. Lo satisface
// *attempts/postgres.Limiter, conectado en main.
type AttemptLimiter interface {
	// Take cuenta un intento en todas las claves o en ninguna. Si alguna
	// está en su tope devuelve *attempts.LimitError.
	Take(ctx context.Context, keys ...attempts.Key) error
	// GiveBack devuelve un intento que resultó correcto.
	GiveBack(ctx context.Context, keys ...attempts.Key) error
	// Reset reinicia el contador de una clave (SPEC 06).
	Reset(ctx context.Context, key attempts.Key) error
}
