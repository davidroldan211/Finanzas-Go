package out

import (
	"context"
	"time"

	"finanzas-api/internal/auth/domain"

	"github.com/google/uuid"
)

// SessionRepository es el puerto de salida para persistir sesiones
// (SPEC 04). Cerrar una sesión es borrarla, y borrar una que ya no existe
// no es un error.
type SessionRepository interface {
	// Create guarda la sesión y le asigna un ID.
	Create(ctx context.Context, s *domain.Session) error
	// FindByTokenHash lee la sesión y el estado actual de su dueño en una
	// sola consulta. Devuelve domain.ErrSessionNotFound si no existe; no
	// comprueba si sigue vigente ni si el dueño está activo.
	FindByTokenHash(ctx context.Context, hash string) (*domain.Session, domain.SessionOwner, error)
	// Touch registra el último uso. Nunca crea una fila: si la sesión se
	// cerró entretanto, no hace nada.
	Touch(ctx context.Context, id uuid.UUID, at time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
	// DeleteAll borra todas las sesiones del usuario.
	DeleteAll(ctx context.Context, userID uuid.UUID) error
	// DeleteOthers borra las sesiones del usuario menos keepID.
	DeleteOthers(ctx context.Context, userID, keepID uuid.UUID) error
	// DeleteExpired borra las sesiones del usuario que ya no son válidas en
	// now, por falta de uso o por duración máxima.
	DeleteExpired(ctx context.Context, userID uuid.UUID, now time.Time) error
}
