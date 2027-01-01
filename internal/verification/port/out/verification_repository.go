package out

import (
	"context"
	"time"

	"finanzas-api/internal/verification/domain"

	"github.com/google/uuid"
)

// VerificationRepository es el puerto de salida para persistir códigos de
// verificación. Hay a lo sumo un código por (user_id, purpose): el índice
// único de la migración 00005 lo garantiza.
type VerificationRepository interface {
	// FindByUser devuelve el código del usuario para ese propósito, o
	// domain.ErrVerificationNotFound si no tiene.
	FindByUser(ctx context.Context, userID uuid.UUID, purpose string) (*domain.Verification, error)
	// Upsert crea el código o reemplaza el existente para el mismo
	// (user_id, purpose). Al volver, v.ID es el ID real de la fila.
	Upsert(ctx context.Context, v *domain.Verification) error
	// IncrementAttempts cuenta un intento de forma atómica, solo si al
	// código le quedan intentos, y devuelve el total. Sin intentos
	// disponibles devuelve domain.ErrAttemptsExhausted.
	IncrementAttempts(ctx context.Context, id uuid.UUID) (int, error)
	// MarkUsed marca el código como usado en at, de forma atómica y solo si
	// nadie lo usó antes: de varias peticiones simultáneas gana una. Las
	// demás reciben domain.ErrCodeAlreadyUsed.
	MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error
}
