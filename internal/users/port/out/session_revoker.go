package out

import (
	"context"

	"github.com/google/uuid"
)

// SessionRevoker cierra sesiones de un usuario (SPEC 04). Lo satisface tal
// cual auth/port/in.AuthService, conectado en main; users no importa el
// módulo auth.
type SessionRevoker interface {
	RevokeAll(ctx context.Context, userID uuid.UUID) error
	// RevokeOthers cierra todas menos keepSessionID.
	RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error
}
