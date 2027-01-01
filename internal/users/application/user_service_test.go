package application

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"
	"finanzas-api/internal/users/port/out"

	"github.com/google/uuid"
)

type stubUserRepository struct {
	saveFunc              func(ctx context.Context, u *domain.User) error
	updateFunc            func(ctx context.Context, u *domain.User) error
	findByIDFunc          func(ctx context.Context, id uuid.UUID) (*domain.User, error)
	findByEmailFunc       func(ctx context.Context, email string) (*domain.User, error)
	deleteFunc            func(ctx context.Context, id uuid.UUID) error
	listFunc              func(ctx context.Context, limit, offset int) ([]*domain.User, error)
	existsByEmailFunc     func(ctx context.Context, email string) (bool, error)
	changeEmailFunc       func(ctx context.Context, id uuid.UUID, email string, verifiedAt time.Time) error
	markEmailVerifiedFunc func(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error
	setPasswordFunc       func(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error
	setMainCurrencyFunc   func(ctx context.Context, id uuid.UUID, currency money.Currency) error

	saveCalled          bool
	existsByEmailCalled bool
}

func (s *stubUserRepository) Save(ctx context.Context, u *domain.User) error {
	s.saveCalled = true
	if s.saveFunc != nil {
		return s.saveFunc(ctx, u)
	}
	return nil
}

func (s *stubUserRepository) Update(ctx context.Context, u *domain.User) error {
	if s.updateFunc != nil {
		return s.updateFunc(ctx, u)
	}
	return nil
}

func (s *stubUserRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if s.findByIDFunc != nil {
		return s.findByIDFunc(ctx, id)
	}
	return nil, domain.ErrUserNotFound
}

func (s *stubUserRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	if s.findByEmailFunc != nil {
		return s.findByEmailFunc(ctx, email)
	}
	return nil, domain.ErrUserNotFound
}

func (s *stubUserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	if s.deleteFunc != nil {
		return s.deleteFunc(ctx, id)
	}
	return nil
}

func (s *stubUserRepository) List(ctx context.Context, limit, offset int) ([]*domain.User, error) {
	if s.listFunc != nil {
		return s.listFunc(ctx, limit, offset)
	}
	return nil, nil
}

func (s *stubUserRepository) ChangeEmail(ctx context.Context, id uuid.UUID, email string, verifiedAt time.Time) error {
	if s.changeEmailFunc != nil {
		return s.changeEmailFunc(ctx, id, email, verifiedAt)
	}
	return nil
}

func (s *stubUserRepository) MarkEmailVerified(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error {
	if s.markEmailVerifiedFunc != nil {
		return s.markEmailVerifiedFunc(ctx, id, verifiedAt)
	}
	return nil
}

func (s *stubUserRepository) SetPassword(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error {
	if s.setPasswordFunc != nil {
		return s.setPasswordFunc(ctx, id, hash, verifiedAt)
	}
	return nil
}

func (s *stubUserRepository) SetMainCurrency(ctx context.Context, id uuid.UUID, currency money.Currency) error {
	if s.setMainCurrencyFunc != nil {
		return s.setMainCurrencyFunc(ctx, id, currency)
	}
	return nil
}

func (s *stubUserRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	s.existsByEmailCalled = true
	if s.existsByEmailFunc != nil {
		return s.existsByEmailFunc(ctx, email)
	}
	return false, nil
}

// stubStarter registra las llamadas a Start (SPEC 02).
type stubStarter struct {
	calls []startCall
	err   error
}

type startCall struct {
	userID uuid.UUID
	email  string
}

func (s *stubStarter) Start(ctx context.Context, userID uuid.UUID, email string) error {
	s.calls = append(s.calls, startCall{userID: userID, email: email})
	return s.err
}

type stubPasswordHasher struct {
	hashFunc func(plain string) (string, error)
}

func (h *stubPasswordHasher) Hash(plain string) (string, error) {
	if h.hashFunc != nil {
		return h.hashFunc(plain)
	}
	return "hashed:" + plain, nil
}

// stubRevoker registra los cierres de sesión (SPEC 04).
type stubRevoker struct {
	revoked []uuid.UUID
	err     error
	onCall  func()
}

func (r *stubRevoker) RevokeAll(ctx context.Context, userID uuid.UUID) error {
	if r.onCall != nil {
		r.onCall()
	}
	r.revoked = append(r.revoked, userID)
	return r.err
}
func (r *stubRevoker) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	return errors.New("unexpected RevokeOthers")
}

// newTestService arma el servicio sin los puertos del cambio de correo:
// esos casos de uso se prueban en email_change_test.go.
func newTestService(repo out.UserRepository, hasher out.PasswordHasher, starter out.EmailVerificationStarter) in.UserService {
	return NewUserService(repo, hasher, starter, nil, nil, nil, nil, nil, &stubRevoker{}, &stubLimiter{})
}

func TestCreate_HashesPassword_NeverStoresPlainText(t *testing.T) {
	var user *domain.User
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error {
		user = u
		return nil
	}}
	hasher := &stubPasswordHasher{}
	svc := newTestService(repo, hasher, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: "plain-text-password",
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	if user.PasswordHash == "plain-text-password" {
		t.Fatal("Create stored the plain text password instead of the hash")
	}
	if user.PasswordHash != "hashed:plain-text-password" {
		t.Fatalf("expected hashed password to reach the repository, got %q", user.PasswordHash)
	}
	if !repo.saveCalled {
		t.Fatal("expected repo.Save to be called")
	}
}

func TestCreate_EmailAlreadyTaken_ReturnsNilWithoutSaving(t *testing.T) {
	repo := &stubUserRepository{
		existsByEmailFunc: func(ctx context.Context, email string) (bool, error) { return true, nil },
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})

	if err != nil {
		t.Fatalf("expected nil for an existing email (A5), got %v", err)
	}
	if repo.saveCalled {
		t.Fatal("expected repo.Save NOT to be called when email is taken")
	}
}

func TestCreate_InvalidData_DoesNotCallRepository(t *testing.T) {
	repo := &stubUserRepository{}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{Email: "", FirstName: "", LastName: ""})

	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
	if repo.saveCalled || repo.existsByEmailCalled {
		t.Fatal("expected repository not to be touched on invalid data")
	}
}

func TestCreate_HasherError_Propagates(t *testing.T) {
	boom := errors.New("hasher exploded")
	repo := &stubUserRepository{}
	hasher := &stubPasswordHasher{hashFunc: func(string) (string, error) { return "", boom }}
	svc := newTestService(repo, hasher, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})

	if !errors.Is(err, boom) {
		t.Fatalf("expected hasher error to propagate, got %v", err)
	}
	if repo.saveCalled {
		t.Fatal("expected repo.Save NOT to be called when hashing fails")
	}
}

func TestGetByID_ZeroID_DoesNotTouchRepository(t *testing.T) {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			t.Fatal("repository should not be called with a zero ID")
			return nil, nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	_, err := svc.GetByID(context.Background(), adminActor, uuid.Nil)
	if !errors.Is(err, domain.ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

func TestGetByID_NotFound_Propagates(t *testing.T) {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			return nil, domain.ErrUserNotFound
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	_, err := svc.GetByID(context.Background(), adminActor, uuid.New())
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestDelete_ZeroID(t *testing.T) {
	svc := newTestService(&stubUserRepository{}, &stubPasswordHasher{}, &stubStarter{})
	if err := svc.Delete(context.Background(), uuid.Nil); !errors.Is(err, domain.ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

func TestList_ClampsLimit(t *testing.T) {
	cases := []struct {
		name          string
		limit, offset int
		expectLimit   int
		expectErr     bool
	}{
		{"zero limit defaults to 10", 0, 0, 10, false},
		{"limit above 100 clamps to 100", 500, 0, 100, false},
		{"negative limit errors", -1, 0, 0, true},
		{"negative offset errors", 10, -1, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotLimit int
			repo := &stubUserRepository{
				listFunc: func(ctx context.Context, limit, offset int) ([]*domain.User, error) {
					gotLimit = limit
					return nil, nil
				},
			}
			svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

			_, err := svc.List(context.Background(), in.ListUsersQuery{Limit: tc.limit, Offset: tc.offset})

			if tc.expectErr {
				var ve *domain.ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("expected *ValidationError, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("List returned error: %v", err)
			}
			if gotLimit != tc.expectLimit {
				t.Fatalf("expected limit %d, got %d", tc.expectLimit, gotLimit)
			}
		})
	}
}

var adminActor = in.Actor{ID: uuid.New(), Role: domain.RoleAdmin}

// acceptedPlain es una contraseña de prueba que cumple la política de SPEC 01
// y no contiene el correo ni el nombre de los usuarios de prueba. El nombre
// evita la palabra "password": gosec (G101) la tomaría por una credencial.
const acceptedPlain = "rio-cometa-azul"

func ptr[T any](v T) *T { return &v }

// --- Autorización (GHSA-j36w-x5rp-5f3w) ---

func TestCreate_AlwaysAssignsUserRole(t *testing.T) {
	var user *domain.User
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error {
		user = u
		return nil
	}}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if user.Role != domain.RoleUser {
		t.Fatalf("expected role %q, got %q", domain.RoleUser, user.Role)
	}
}

func TestGetByID_OtherUser_ReturnsNotFoundWithoutTouchingRepository(t *testing.T) {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			t.Fatal("repository should not be called for another user's ID")
			return nil, nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})
	actor := in.Actor{ID: uuid.New(), Role: domain.RoleUser}

	_, err := svc.GetByID(context.Background(), actor, uuid.New())
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestGetByID_Self_Allowed(t *testing.T) {
	self := &domain.User{ID: uuid.New(), Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return self, nil },
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	got, err := svc.GetByID(context.Background(), in.Actor{ID: self.ID, Role: domain.RoleUser}, self.ID)
	if err != nil || got != self {
		t.Fatalf("expected own user, got %v, %v", got, err)
	}
}

func TestGetByID_Admin_CanReadAnyUser(t *testing.T) {
	other := &domain.User{ID: uuid.New(), Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return other, nil },
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	if _, err := svc.GetByID(context.Background(), adminActor, other.ID); err != nil {
		t.Fatalf("admin should read any user, got %v", err)
	}
}

func TestGetByID_ActorWithNilID_CannotReadAnyone(t *testing.T) {
	svc := newTestService(&stubUserRepository{}, &stubPasswordHasher{}, &stubStarter{})

	_, err := svc.GetByID(context.Background(), in.Actor{Role: domain.RoleUser}, uuid.New())
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestUpdate_OtherUser_ReturnsNotFound(t *testing.T) {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			t.Fatal("repository should not be called for another user's ID")
			return nil, nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})
	actor := in.Actor{ID: uuid.New(), Role: domain.RoleUser}

	_, err := svc.Update(context.Background(), actor, in.UpdateUserCommand{ID: uuid.New(), FirstName: ptr("X")})
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestUpdate_UserCannotChangeOwnRoleOrStatus(t *testing.T) {
	cases := map[string]in.UpdateUserCommand{
		"role":      {Role: ptr(domain.RoleAdmin)},
		"is_active": {IsActive: ptr(false)},
	}
	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			self := uuid.New()
			repo := &stubUserRepository{
				findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
					t.Fatal("repository should not be called when the change is forbidden")
					return nil, nil
				},
			}
			svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})
			cmd.ID = self

			_, err := svc.Update(context.Background(), in.Actor{ID: self, Role: domain.RoleUser}, cmd)
			if !errors.Is(err, domain.ErrForbidden) {
				t.Fatalf("expected ErrForbidden, got %v", err)
			}
		})
	}
}

func TestUpdate_AdminCanPromoteUser(t *testing.T) {
	target := &domain.User{ID: uuid.New(), Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser, IsActive: true}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return target, nil },
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	got, err := svc.Update(context.Background(), adminActor, in.UpdateUserCommand{ID: target.ID, Role: ptr(domain.RoleAdmin)})
	if err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	if got.Role != domain.RoleAdmin {
		t.Fatalf("expected role admin, got %q", got.Role)
	}
}

func TestUpdate_InvalidRole_IsValidationError(t *testing.T) {
	target := &domain.User{ID: uuid.New(), Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return target, nil },
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	_, err := svc.Update(context.Background(), adminActor, in.UpdateUserCommand{ID: target.ID, Role: ptr("superadmin")})
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || ve.Fields["role"] == "" {
		t.Fatalf("expected validation error on role, got %v", err)
	}
	if target.Role != domain.RoleUser {
		t.Fatalf("role must not change on validation error, got %q", target.Role)
	}
}

// --- SPEC 01: orden del registro ---

func TestCreate_InvalidPassword_IsValidationErrorWithoutHashing(t *testing.T) {
	repo := &stubUserRepository{}
	hasherCalled := false
	hasher := &stubPasswordHasher{hashFunc: func(string) (string, error) {
		hasherCalled = true
		return "hashed", nil
	}}
	svc := newTestService(repo, hasher, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: "corta",
	})

	var ve *domain.ValidationError
	if !errors.As(err, &ve) || ve.Fields["password"] == "" {
		t.Fatalf("expected validation error on password, got %v", err)
	}
	if hasherCalled || repo.existsByEmailCalled || repo.saveCalled {
		t.Fatal("expected neither hasher nor repository to be called on invalid data")
	}
}

func TestCreate_MergesUserAndPasswordFieldErrors(t *testing.T) {
	svc := newTestService(&stubUserRepository{}, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "no-es-correo", FirstName: "", LastName: "Pérez", Password: "corta",
	})

	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
	for _, field := range []string{"email", "first_name", "password"} {
		if ve.Fields[field] == "" {
			t.Errorf("expected field %q in %v", field, ve.Fields)
		}
	}
}

func TestCreate_ExistingEmail_HashesBeforeCheckingExistence(t *testing.T) {
	var calls []string
	repo := &stubUserRepository{
		existsByEmailFunc: func(ctx context.Context, email string) (bool, error) {
			calls = append(calls, "exists")
			return true, nil
		},
	}
	hasher := &stubPasswordHasher{hashFunc: func(plain string) (string, error) {
		calls = append(calls, "hash")
		return "hashed", nil
	}}
	svc := newTestService(repo, hasher, &stubStarter{})

	_ = svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})

	if len(calls) != 2 || calls[0] != "hash" || calls[1] != "exists" {
		t.Fatalf("expected exactly [hash exists], got %v", calls)
	}
	if repo.saveCalled {
		t.Fatal("expected repo.Save NOT to be called when email exists")
	}
}

func TestCreate_RoleOfSavedUserIsUser(t *testing.T) {
	var saved *domain.User
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error {
		saved = u
		return nil
	}}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	if err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	}); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if saved == nil || saved.Role != domain.RoleUser {
		t.Fatalf("expected saved user with role %q, got %+v", domain.RoleUser, saved)
	}
	if saved.EmailVerifiedAt != nil {
		t.Fatalf("expected EmailVerifiedAt nil on registration, got %v", saved.EmailVerifiedAt)
	}
}

// --- SPEC 01: registro indistinguible ---

func TestCreate_SaveEmailTaken_ReturnsNil(t *testing.T) {
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error {
		return domain.ErrEmailTaken
	}}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})
	if err != nil {
		t.Fatalf("expected nil when Save reports a concurrent duplicate, got %v", err)
	}
	if !repo.saveCalled {
		t.Fatal("expected repo.Save to be called")
	}
}

func TestCreate_SaveOtherError_Propagates(t *testing.T) {
	boom := errors.New("db down")
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error { return boom }}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: "a@b.com", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected Save error to propagate, got %v", err)
	}
}

func TestCreate_NeverLogsTheEmail(t *testing.T) {
	const email = "registro-privado@ejemplo.co"
	repos := map[string]*stubUserRepository{
		"correo existente": {existsByEmailFunc: func(ctx context.Context, e string) (bool, error) { return true, nil }},
		"carrera en Save":  {saveFunc: func(ctx context.Context, u *domain.User) error { return domain.ErrEmailTaken }},
		"registro nuevo":   {},
	}
	for name, repo := range repos {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prev, prevFlags := log.Writer(), log.Flags()
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

			svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})
			if err := svc.Create(context.Background(), in.CreateUserCommand{
				Email: email, FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
			}); err != nil {
				t.Fatalf("Create returned error: %v", err)
			}
			if strings.Contains(buf.String(), email) {
				t.Fatalf("email leaked to logs: %q", buf.String())
			}
		})
	}
}

// --- SPEC 02: marcar el correo verificado ---

// Guarda solo la fecha: un Update de todo el usuario desharía lo que otra
// petición cambió entre la lectura y la escritura.
func TestMarkEmailVerified_UnverifiedUser_WritesOnlyTheDate(t *testing.T) {
	user := &domain.User{ID: uuid.New(), Email: "ana@ejemplo.co", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser}
	var gotID uuid.UUID
	var gotAt time.Time
	calls := 0
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return user, nil },
		updateFunc: func(ctx context.Context, u *domain.User) error {
			t.Fatal("Update must not be called to verify an email")
			return nil
		},
		markEmailVerifiedFunc: func(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error {
			calls++
			gotID, gotAt = id, verifiedAt
			return nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{}).(*userService)
	fixed := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixed }

	if err := svc.MarkEmailVerified(context.Background(), user.ID); err != nil {
		t.Fatalf("MarkEmailVerified returned error: %v", err)
	}
	if calls != 1 || gotID != user.ID || !gotAt.Equal(fixed) {
		t.Fatalf("expected one write of %v for %v, got %d of %v for %v", fixed, user.ID, calls, gotAt, gotID)
	}
}

func TestMarkEmailVerified_AlreadyVerified_DoesNotWrite(t *testing.T) {
	verifiedAt := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	user := &domain.User{ID: uuid.New(), Email: "ana@ejemplo.co", EmailVerifiedAt: &verifiedAt}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) { return user, nil },
		markEmailVerifiedFunc: func(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error {
			t.Fatal("repository must not write for an already verified user")
			return nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	if err := svc.MarkEmailVerified(context.Background(), user.ID); err != nil {
		t.Fatalf("MarkEmailVerified returned error: %v", err)
	}
}

// Incluye al usuario que se elimina entre la lectura y la escritura.
func TestMarkEmailVerified_PropagatesWriteErrors(t *testing.T) {
	for _, want := range []error{domain.ErrUserNotFound, errors.New("db down")} {
		repo := &stubUserRepository{
			findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
				return &domain.User{ID: id}, nil
			},
			markEmailVerifiedFunc: func(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error { return want },
		}
		svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

		if err := svc.MarkEmailVerified(context.Background(), uuid.New()); !errors.Is(err, want) {
			t.Fatalf("expected %v, got %v", want, err)
		}
	}
}

func TestMarkEmailVerified_UnknownUser_ReturnsNotFound(t *testing.T) {
	svc := newTestService(&stubUserRepository{}, &stubPasswordHasher{}, &stubStarter{})

	if err := svc.MarkEmailVerified(context.Background(), uuid.New()); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestMarkEmailVerified_ZeroID_DoesNotTouchRepository(t *testing.T) {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			t.Fatal("repository must not be called with a zero ID")
			return nil, nil
		},
	}
	svc := newTestService(repo, &stubPasswordHasher{}, &stubStarter{})

	if err := svc.MarkEmailVerified(context.Background(), uuid.Nil); !errors.Is(err, domain.ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}
}

// --- SPEC 02: el registro inicia la verificación ---

func TestCreate_NewUser_StartsVerificationOnce(t *testing.T) {
	savedID := uuid.New()
	repo := &stubUserRepository{saveFunc: func(ctx context.Context, u *domain.User) error {
		u.ID = savedID
		return nil
	}}
	starter := &stubStarter{}
	svc := newTestService(repo, &stubPasswordHasher{}, starter)

	if err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: " Ana@Ejemplo.co", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	}); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if len(starter.calls) != 1 {
		t.Fatalf("expected Start once, got %d calls", len(starter.calls))
	}
	if got := starter.calls[0]; got.userID != savedID || got.email != "ana@ejemplo.co" {
		t.Fatalf("expected Start(%v, ana@ejemplo.co), got %+v", savedID, got)
	}
}

func TestCreate_ExistingEmailOrRace_DoesNotStartVerification(t *testing.T) {
	cases := map[string]*stubUserRepository{
		"correo existente": {existsByEmailFunc: func(ctx context.Context, e string) (bool, error) { return true, nil }},
		"carrera en Save":  {saveFunc: func(ctx context.Context, u *domain.User) error { return domain.ErrEmailTaken }},
	}
	for name, repo := range cases {
		t.Run(name, func(t *testing.T) {
			starter := &stubStarter{}
			svc := newTestService(repo, &stubPasswordHasher{}, starter)

			if err := svc.Create(context.Background(), in.CreateUserCommand{
				Email: "ana@ejemplo.co", FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
			}); err != nil {
				t.Fatalf("Create returned error: %v", err)
			}
			if len(starter.calls) != 0 {
				t.Fatalf("expected no Start for an existing email, got %+v", starter.calls)
			}
		})
	}
}

func TestCreate_StartFails_ReturnsNilAndLogsWithoutEmail(t *testing.T) {
	const email = "registro-privado@ejemplo.co"
	starter := &stubStarter{err: errors.New("verification: upsert: fallo con " + email)}
	svc := newTestService(&stubUserRepository{}, &stubPasswordHasher{}, starter)

	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if err := svc.Create(context.Background(), in.CreateUserCommand{
		Email: email, FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain,
	}); err != nil {
		t.Fatalf("expected nil when Start fails, got %v", err)
	}
	if out := buf.String(); out == "" || strings.Contains(out, email) {
		t.Fatalf("expected a log line without the email, got %q", out)
	}
}
