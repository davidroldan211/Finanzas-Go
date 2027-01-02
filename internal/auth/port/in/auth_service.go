package in

import (
	"context"

	"finanzas-api/internal/auth/domain"

	"github.com/google/uuid"
)

// AuthService es el puerto de entrada del módulo auth.
type AuthService interface {
	// Login abre una sesión y devuelve su token en claro y el usuario que
	// entró. Con demasiados fallos devuelve *attempts.LimitError (SPEC 05).
	Login(ctx context.Context, cmd LoginCommand) (LoginResult, error)
	// Authenticate valida el token de una petición. Lo usa el guard.
	// Devuelve domain.ErrInvalidToken ante cualquier token que no sirva
	// (desconocido, de una sesión cerrada o vencida, o de un usuario
	// inactivo) y otro error si la base falla.
	Authenticate(ctx context.Context, token string) (domain.Identity, error)
	// Logout cierra la sesión de actor; LogoutAll, todas las de su usuario.
	Logout(ctx context.Context, actor domain.Identity) error
	LogoutAll(ctx context.Context, actor domain.Identity) error
	// RevokeAll y RevokeOthers cierran las sesiones de un usuario; la
	// segunda conserva keepSessionID. No tienen ruta HTTP ni reciben actor:
	// las llama el módulo users, que ya autorizó la operación, a través de
	// su puerto out.SessionRevoker.
	RevokeAll(ctx context.Context, userID uuid.UUID) error
	RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error
}

// LoginCommand transporta las credenciales. ClientIP solo se usa para
// contar intentos (SPEC 05).
type LoginCommand struct {
	Email    string
	Password string
	ClientIP string
}

// LoginResult es una sesión recién abierta. Token solo existe aquí y en la
// respuesta al cliente: la base guarda su hash.
type LoginResult struct {
	Token  string
	UserID uuid.UUID
}
