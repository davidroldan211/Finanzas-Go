package application

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"
	"finanzas-api/internal/users/port/out"

	"github.com/google/uuid"
)

type userService struct {
	repo          out.UserRepository
	hasher        out.PasswordHasher
	starter       out.EmailVerificationStarter
	passwords     out.PasswordVerifier
	emailCodes    out.EmailChangeVerifier
	notifier      out.EmailChangeNotifier
	resetCodes    out.PasswordResetVerifier
	resetNotifier out.PasswordChangeNotifier
	sessions      out.SessionRevoker
	limiter       out.AttemptLimiter
	now           func() time.Time
}

// NewUserService construye el puerto de entrada in.UserService. Depende
// solo de puertos de salida: ni gin ni gorm ni bcrypt aparecen aquí.
func NewUserService(
	repo out.UserRepository,
	hasher out.PasswordHasher,
	starter out.EmailVerificationStarter,
	passwords out.PasswordVerifier,
	emailCodes out.EmailChangeVerifier,
	notifier out.EmailChangeNotifier,
	resetCodes out.PasswordResetVerifier,
	resetNotifier out.PasswordChangeNotifier,
	sessions out.SessionRevoker,
	limiter out.AttemptLimiter,
) in.UserService {
	return &userService{
		repo: repo, hasher: hasher, starter: starter,
		passwords: passwords, emailCodes: emailCodes, notifier: notifier, sessions: sessions,
		resetCodes: resetCodes, resetNotifier: resetNotifier,
		limiter: limiter,
		now:     time.Now,
	}
}

// Create es el registro público. El rol siempre es user; un admin solo se
// crea promoviendo a un usuario existente vía Update.
//
// Orden (SPEC 01): validar datos y contraseña, hashear y solo después
// consultar si el correo existe. Hashear antes iguala el costo de bcrypt
// entre un correo nuevo y uno ya registrado (A5).
//
// Entre validar y hashear se cuenta el registro contra el tope por IP
// (SPEC 05). Cuentan todos, también los de un correo que ya existe.
//
// Un correo ya registrado (también de un usuario eliminado) devuelve nil sin
// guardar nada, igual que un registro nuevo. Una carrera entre dos registros
// con el mismo correo llega como ErrEmailTaken desde Save y también termina
// en nil. Ninguno de los dos caminos se registra en logs: el correo es
// Confidencial y su presencia en un log delataría que existe.
//
// Solo un usuario recién guardado inicia la verificación de su correo
// (SPEC 02, C7). Si iniciarla falla, el registro igual devuelve nil: la
// persona puede pedir otro código con "reenviar", y la respuesta sigue
// siendo idéntica a la de un correo existente.
func (s *userService) Create(ctx context.Context, cmd in.CreateUserCommand) error {
	user, err := validateRegistration(cmd)
	if err != nil {
		return err
	}

	if err := s.limiter.Take(ctx, attempts.RegisterIP.For(attempts.IPSubject(cmd.ClientIP))); err != nil {
		return err
	}

	hash, err := s.hasher.Hash(cmd.Password)
	if err != nil {
		return err
	}

	exists, err := s.repo.ExistsByEmail(ctx, user.Email)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	user.PasswordHash = hash
	if err := s.repo.Save(ctx, user); err != nil {
		if errors.Is(err, domain.ErrEmailTaken) {
			return nil
		}
		return err
	}

	if err := s.starter.Start(ctx, user.ID, user.Email); err != nil {
		// Solo el ID: el correo es Confidencial (C7). Se quita también del
		// texto del error por si una capa inferior lo repite.
		msg := strings.ReplaceAll(err.Error(), user.Email, "[correo]")
		log.Printf("users: no se pudo iniciar la verificación del correo del usuario %s: %s", user.ID, msg)
	}
	return nil
}

// validateRegistration construye el usuario y aplica la política de
// contraseñas, reuniendo todos los campos inválidos en un solo
// ValidationError. No toca el repositorio ni el hasher.
func validateRegistration(cmd in.CreateUserCommand) (*domain.User, error) {
	fields := map[string]string{}

	user, err := domain.NewUser(cmd.Email, cmd.FirstName, cmd.LastName, "", domain.RoleUser)
	if err != nil {
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			return nil, err
		}
		for k, v := range ve.Fields {
			fields[k] = v
		}
	}

	if msg := domain.ValidatePassword(cmd.Password, cmd.Email, cmd.FirstName, cmd.LastName); msg != "" {
		fields["password"] = msg
	}

	if len(fields) > 0 {
		return nil, &domain.ValidationError{Fields: fields}
	}
	return user, nil
}

func (s *userService) GetByID(ctx context.Context, actor in.Actor, id uuid.UUID) (*domain.User, error) {
	if id == uuid.Nil {
		return nil, domain.ErrInvalidUserID
	}
	// Un usuario ajeno responde igual que uno inexistente: no se revela
	// qué IDs existen.
	if !actor.CanAccess(id) {
		return nil, domain.ErrUserNotFound
	}
	return s.repo.FindByID(ctx, id)
}

func (s *userService) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, &domain.ValidationError{Fields: map[string]string{"email": "el email es obligatorio"}}
	}
	return s.repo.FindByEmail(ctx, email)
}

func (s *userService) Update(ctx context.Context, actor in.Actor, cmd in.UpdateUserCommand) (*domain.User, error) {
	if cmd.ID == uuid.Nil {
		return nil, domain.ErrInvalidUserID
	}
	if !actor.CanAccess(cmd.ID) {
		return nil, domain.ErrUserNotFound
	}
	// Rol y estado de la cuenta son decisiones de administración.
	if !actor.IsAdmin() && (cmd.Role != nil || cmd.IsActive != nil) {
		return nil, domain.ErrForbidden
	}

	user, err := s.repo.FindByID(ctx, cmd.ID)
	if err != nil {
		return nil, err
	}

	if err := user.ApplyUpdate(cmd.FirstName, cmd.LastName, cmd.Role, cmd.IsActive); err != nil {
		return nil, err
	}

	if err := s.repo.Update(ctx, user); err != nil {
		return nil, err
	}
	// Al desactivar se cierran todas las sesiones, para que no revivan si
	// el usuario se reactiva (SPEC 04, C5). Va después de guardar: así nadie
	// entra entre los dos pasos. Se hace aunque ya estuviera inactivo, para
	// poder repetir la petición si este cierre falla.
	if cmd.IsActive != nil && !*cmd.IsActive {
		if err := s.sessions.RevokeAll(ctx, user.ID); err != nil {
			return nil, err
		}
	}
	return user, nil
}

func (s *userService) Delete(ctx context.Context, id uuid.UUID) error {
	if id == uuid.Nil {
		return domain.ErrInvalidUserID
	}
	if _, err := s.repo.FindByID(ctx, id); err != nil {
		return err
	}
	// Primero las sesiones: si cerrarlas falla, el usuario sigue existiendo
	// y la petición se puede repetir (SPEC 04).
	if err := s.sessions.RevokeAll(ctx, id); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}

// MarkEmailVerified marca el correo del usuario como verificado. Si ya lo
// estaba, no escribe nada.
func (s *userService) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return domain.ErrInvalidUserID
	}
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return err
	}
	if user.IsEmailVerified() {
		return nil
	}
	user.MarkEmailVerified(s.now())
	return s.repo.Update(ctx, user)
}

func (s *userService) List(ctx context.Context, q in.ListUsersQuery) ([]*domain.User, error) {
	limit, offset := q.Limit, q.Offset
	if limit < 0 || offset < 0 {
		return nil, &domain.ValidationError{Fields: map[string]string{"pagination": "limit y offset deben ser no negativos"}}
	}

	// Valor por defecto para limit.
	if limit == 0 {
		limit = 10
	}
	// Máximo 100 usuarios por página.
	if limit > 100 {
		limit = 100
	}

	return s.repo.List(ctx, limit, offset)
}
