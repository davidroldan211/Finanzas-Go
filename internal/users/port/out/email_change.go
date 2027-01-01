package out

import (
	"context"

	"github.com/google/uuid"
)

// PasswordVerifier comprueba la contraseña actual antes de un cambio de
// correo (SPEC 03). Lo satisface security.BcryptHasher.
type PasswordVerifier interface {
	Matches(plain, hash string) bool
}

// EmailChangeVerifier maneja el código que demuestra que un correo pendiente
// es del usuario. Lo implementa un adaptador en cmd/finanzas sobre el
// módulo verification, que traduce sus errores a los de users: ninguno de
// los dos módulos importa al otro.
type EmailChangeVerifier interface {
	// Start guarda un código para newEmail y lo envía solo si deliver es
	// true. Devuelve domain.ErrEmailChangeTooSoon si no pasó la espera
	// mínima, sin que dependa de deliver.
	Start(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error
	// Confirm gasta el código y devuelve el correo que quedó demostrado.
	// Ante cualquier falla de negocio devuelve domain.ErrInvalidEmailCode.
	Confirm(ctx context.Context, userID uuid.UUID, code string) (newEmail string, err error)
}

// EmailChangeNotifier avisa al correo anterior que el correo del usuario
// cambió.
type EmailChangeNotifier interface {
	SendEmailChangedNotice(ctx context.Context, to string) error
}
