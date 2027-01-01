package out

import (
	"context"

	"github.com/google/uuid"
)

// PasswordResetVerifier maneja el código que permite recuperar la
// contraseña (SPEC 06). Lo implementa un adaptador en cmd/finanzas sobre el
// módulo verification, que traduce sus errores a los de users: ninguno de
// los dos módulos importa al otro.
type PasswordResetVerifier interface {
	// Start guarda un código y lo envía a email. Devuelve
	// domain.ErrPasswordResetTooSoon si no pasó la espera mínima.
	Start(ctx context.Context, userID uuid.UUID, email string) error
	// Check valida el código sin gastarlo y devuelve su ID. Ante cualquier
	// falla de negocio devuelve domain.ErrInvalidResetCode.
	Check(ctx context.Context, userID uuid.UUID, email, code string) (codeID uuid.UUID, err error)
	// Spend gasta un código ya validado. Si ya no se puede gastar devuelve
	// domain.ErrInvalidResetCode.
	Spend(ctx context.Context, codeID uuid.UUID) error
}

// PasswordChangeNotifier avisa al usuario que su contraseña cambió.
type PasswordChangeNotifier interface {
	SendPasswordChangedNotice(ctx context.Context, to string) error
}
