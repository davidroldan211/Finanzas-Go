package out

import (
	"context"
	"time"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
)

// UserRepository es el puerto de salida que la aplicación usa para
// persistir y consultar usuarios. Lo implementa un adaptador de salida
// (p.ej. adapter/out/postgres).
type UserRepository interface {
	Save(ctx context.Context, u *domain.User) error
	// Update guarda los cambios de un usuario no eliminado, salvo el correo,
	// la fecha en que se verificó, la contraseña y la moneda principal: para
	// eso están ChangeEmail, MarkEmailVerified, SetPassword y
	// SetMainCurrency. Devuelve domain.ErrUserNotFound si no hay un usuario
	// vigente con ese ID.
	Update(ctx context.Context, u *domain.User) error
	FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	FindByEmail(ctx context.Context, email string) (*domain.User, error)
	Delete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, limit, offset int) ([]*domain.User, error)
	ExistsByEmail(ctx context.Context, email string) (bool, error)
	// ChangeEmail escribe email y email_verified_at de un usuario no
	// eliminado, en una sola sentencia (SPEC 03). Devuelve
	// domain.ErrEmailTaken si otro usuario ya tiene ese correo y
	// domain.ErrUserNotFound si no hay un usuario vigente con ese ID.
	ChangeEmail(ctx context.Context, id uuid.UUID, email string, verifiedAt time.Time) error
	// MarkEmailVerified escribe email_verified_at, solo si estaba en NULL, de
	// un usuario no eliminado y en una sola sentencia. Es idempotente:
	// conserva una fecha anterior. Devuelve domain.ErrUserNotFound si no hay
	// un usuario vigente con ese ID.
	MarkEmailVerified(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error
	// SetPassword escribe la contraseña y, solo si estaba en NULL,
	// email_verified_at, en una sola sentencia (SPEC 06). Solo de un usuario
	// activo y no eliminado; si no, domain.ErrUserNotFound. Es la única
	// escritura de la contraseña de un usuario existente.
	SetPassword(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error
	// SetMainCurrency escribe solo la moneda principal de un usuario no
	// eliminado; si no hay ninguno, domain.ErrUserNotFound. Es la única
	// escritura de la moneda de un usuario existente (SPEC 07).
	SetMainCurrency(ctx context.Context, id uuid.UUID, currency money.Currency) error
}
