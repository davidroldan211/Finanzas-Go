package in

import (
	"context"

	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
)

// UserService es el puerto de entrada del módulo users: lo que la
// aplicación ofrece a sus adaptadores de entrada (p.ej. adapter/in/http).
//
// Create, RequestEmailChange, ConfirmEmailChange, RequestPasswordReset y
// ResetPassword devuelven *attempts.LimitError al llegar a un tope de
// intentos (SPEC 05).
type UserService interface {
	// Create es el registro público: siempre crea un usuario con rol user.
	// Devuelve nil tanto si creó el usuario como si el correo ya existía:
	// el llamador no puede distinguirlos (A5). Solo devuelve error si los
	// datos son inválidos (*domain.ValidationError) o por una falla interna.
	Create(ctx context.Context, cmd CreateUserCommand) error
	// GetByID solo devuelve el usuario si actor es ese usuario o un admin.
	GetByID(ctx context.Context, actor Actor, id uuid.UUID) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	// Update solo permite actualizar al propio usuario, o a cualquiera si
	// actor es admin. Role e IsActive solo los puede cambiar un admin. El
	// correo no se cambia aquí, sino con RequestEmailChange. Desactivar a
	// un usuario cierra todas sus sesiones (SPEC 04).
	Update(ctx context.Context, actor Actor, cmd UpdateUserCommand) (*domain.User, error)
	// Delete cierra todas las sesiones del usuario y lo elimina.
	Delete(ctx context.Context, id uuid.UUID) error
	// MarkEmailVerified marca como verificado el correo del usuario. No
	// tiene ruta HTTP ni recibe Actor: solo lo llama el módulo verification
	// a través de su puerto out.EmailConfirmer, conectado en main, después
	// de validar el código (SPEC 02). Es idempotente.
	MarkEmailVerified(ctx context.Context, userID uuid.UUID) error
	List(ctx context.Context, q ListUsersQuery) ([]*domain.User, error)
	// RequestEmailChange envía un código al correo nuevo. Solo el propio
	// usuario puede pedirlo, con su contraseña actual. Devuelve nil también
	// si el correo ya está ocupado, sin enviar nada (SPEC 03, C4).
	RequestEmailChange(ctx context.Context, actor Actor, cmd RequestEmailChangeCommand) error
	// ConfirmEmailChange cambia el correo si el código es válido, cierra las
	// demás sesiones del usuario y avisa al correo anterior. Solo el propio usuario puede confirmarlo.
	ConfirmEmailChange(ctx context.Context, actor Actor, cmd ConfirmEmailChangeCommand) error
	// RequestPasswordReset envía un código para recuperar la contraseña
	// (SPEC 06). Es público y no recibe Actor: la persona no puede iniciar
	// sesión. Devuelve nil también si el correo es desconocido, su usuario
	// está inactivo o todavía no pasó la espera entre códigos, sin enviar
	// nada: el llamador no puede distinguirlos (A5).
	RequestPasswordReset(ctx context.Context, cmd RequestPasswordResetCommand) error
	// ResetPassword pone una contraseña nueva con el código recibido,
	// cierra todas las sesiones del usuario y le avisa por correo (SPEC 06).
	// Es público y no recibe Actor. Toda falla de código o de usuario es
	// domain.ErrInvalidResetCode; devuelve *domain.ValidationError si los
	// datos no cumplen.
	ResetPassword(ctx context.Context, cmd ResetPasswordCommand) error
	// GetPreferences devuelve las preferencias de userID (SPEC 07). Las
	// puede pedir el propio usuario o un admin; cualquier otro recibe
	// domain.ErrUserNotFound.
	GetPreferences(ctx context.Context, actor Actor, userID uuid.UUID) (domain.Preferences, error)
	// UpdatePreferences cambia las preferencias y devuelve las nuevas
	// (SPEC 07). Solo el propio usuario: un admin sobre otro recibe
	// domain.ErrNotOwner y cualquier otro domain.ErrUserNotFound. Devuelve
	// *domain.ValidationError si la moneda no es admitida.
	UpdatePreferences(ctx context.Context, actor Actor, cmd UpdatePreferencesCommand) (domain.Preferences, error)
}

// Actor es quien ejecuta la operación, tomado de un token ya verificado
// por el adaptador de entrada. SessionID es la sesión con la que llegó la
// petición: cambiar el correo la conserva y cierra las demás.
type Actor struct {
	ID        uuid.UUID
	Role      string
	SessionID uuid.UUID
}

// IsAdmin indica si el actor tiene rol de administrador.
func (a Actor) IsAdmin() bool { return a.Role == domain.RoleAdmin }

// CanAccess indica si el actor puede ver o modificar al usuario userID.
func (a Actor) CanAccess(userID uuid.UUID) bool {
	return a.IsAdmin() || (a.ID != uuid.Nil && a.ID == userID)
}

// IsSelf indica si el actor es el usuario userID, sin excepción para un
// admin: el correo es la llave de acceso y solo lo cambia su dueño.
func (a Actor) IsSelf(userID uuid.UUID) bool {
	return a.ID != uuid.Nil && a.ID == userID
}

// CreateUserCommand transporta los datos del registro. Password va en texto
// plano hasta que la aplicación lo hashea vía out.PasswordHasher. No lleva
// rol a propósito: el registro público nunca elige su rol.
type CreateUserCommand struct {
	Email     string
	FirstName string
	LastName  string
	Password  string
	ClientIP  string // solo para contar intentos (SPEC 05)
}

// UpdateUserCommand transporta una actualización parcial: nil significa "no
// cambiar este campo". La aplicación hace el merge, no el adaptador HTTP.
type UpdateUserCommand struct {
	ID        uuid.UUID
	FirstName *string
	LastName  *string
	Role      *string
	IsActive  *bool
}

// RequestEmailChangeCommand transporta el pedido de cambio de correo.
// CurrentPassword va en texto plano hasta que out.PasswordVerifier la
// compara; nunca se guarda ni se registra.
type RequestEmailChangeCommand struct {
	UserID          uuid.UUID
	NewEmail        string
	CurrentPassword string
	ClientIP        string // solo para contar intentos (SPEC 05)
}

// ConfirmEmailChangeCommand transporta el código recibido en el correo
// nuevo. No lleva el correo a propósito: se usa el guardado con el código.
type ConfirmEmailChangeCommand struct {
	UserID   uuid.UUID
	Code     string
	ClientIP string // solo para contar intentos (SPEC 05)
}

// RequestPasswordResetCommand transporta el pedido de un código para
// recuperar la contraseña.
type RequestPasswordResetCommand struct {
	Email    string
	ClientIP string // solo para contar intentos (SPEC 05)
}

// ResetPasswordCommand transporta la contraseña nueva y el código que la
// autoriza. NewPassword va en texto plano hasta que out.PasswordHasher la
// hashea; nunca se guarda ni se registra.
type ResetPasswordCommand struct {
	Email       string
	Code        string
	NewPassword string
	ClientIP    string // solo para contar intentos (SPEC 05)
}

// UpdatePreferencesCommand transporta las preferencias nuevas de un
// usuario. MainCurrency va como llegó; la valida el dominio.
type UpdatePreferencesCommand struct {
	UserID       uuid.UUID
	MainCurrency string
}

// ListUsersQuery transporta los parámetros de paginación.
type ListUsersQuery struct {
	Limit  int
	Offset int
}
