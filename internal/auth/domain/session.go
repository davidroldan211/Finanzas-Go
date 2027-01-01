package domain

import (
	"time"

	"github.com/google/uuid"
)

// Política de las sesiones (SPEC 04). Son reglas de producto, no
// configuración: cambiarlas es una decisión que pasa por una spec.
const (
	// SessionIdleTTL es cuánto vive una sesión sin usarse.
	SessionIdleTTL = 7 * 24 * time.Hour
	// SessionMaxTTL es cuánto vive como máximo desde que el usuario entró,
	// aunque la use a diario.
	SessionMaxTTL = 30 * 24 * time.Hour
	// SessionTouchInterval es el tiempo mínimo entre dos registros de uso:
	// evita una escritura por petición.
	SessionTouchInterval = time.Hour
)

// Session es el acceso abierto de un usuario en un dispositivo. TokenHash
// es el único rastro del token: el token en claro nunca llega a esta
// entidad. Una sesión cerrada no existe; no hay estado "cerrada".
type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	TokenHash  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
}

// NewSession abre una sesión para el usuario en now.
func NewSession(userID uuid.UUID, tokenHash string, now time.Time) *Session {
	return &Session{
		UserID:     userID,
		TokenHash:  tokenHash,
		CreatedAt:  now,
		LastUsedAt: now,
		ExpiresAt:  now.Add(SessionMaxTTL),
	}
}

// IsValid indica si la sesión sigue vigente en now: no llegó a su duración
// máxima ni pasó demasiado tiempo sin usarse.
func (s *Session) IsValid(now time.Time) bool {
	return now.Before(s.ExpiresAt) && now.Before(s.LastUsedAt.Add(SessionIdleTTL))
}

// NeedsTouch indica si ya toca registrar el uso de la sesión en now.
func (s *Session) NeedsTouch(now time.Time) bool {
	return !now.Before(s.LastUsedAt.Add(SessionTouchInterval))
}

// SessionOwner es el estado del dueño de una sesión en el momento de la
// petición, no en el de entrar.
type SessionOwner struct {
	Role string
	// Active es false si el usuario está desactivado o eliminado.
	Active bool
}

// Identity es quien hace una petición, ya autenticado.
type Identity struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Role      string
}
