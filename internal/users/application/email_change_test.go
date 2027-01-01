package application

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

const (
	oldEmail     = "anterior@ejemplo.co"
	pendingEmail = "nueva@ejemplo.co"
	currentPlain = "frase de prueba vigente"
)

// changeWorld registra en orden las llamadas a todos los puertos de salida
// del cambio de correo.
type changeWorld struct {
	user  *domain.User
	taken bool
	calls []string

	startErr, confirmErr, changeErr, noticeErr, revokeErr error

	startedEmail string
	delivered    bool
	savedEmail   string
	savedAt      time.Time
	noticeTo     string
	keptSession  uuid.UUID

	limitOn  string // regla que está en su tope
	takeErr  error  // falla del limitador
	backErr  error
	subjects []string
}

func (w *changeWorld) log(c string) { w.calls = append(w.calls, c) }

func (w *changeWorld) Matches(plain, hash string) bool {
	w.log("password")
	return hash == "hashed:"+plain
}
func (w *changeWorld) Start(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error {
	w.log("start")
	w.startedEmail, w.delivered = newEmail, deliver
	return w.startErr
}
func (w *changeWorld) Confirm(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	w.log("confirm")
	if w.confirmErr != nil {
		return "", w.confirmErr
	}
	return pendingEmail, nil
}
func (w *changeWorld) SendEmailChangedNotice(ctx context.Context, to string) error {
	w.log("notice")
	w.noticeTo = to
	return w.noticeErr
}

func (w *changeWorld) RevokeAll(ctx context.Context, userID uuid.UUID) error {
	w.log("revoke-all")
	return w.revokeErr
}
func (w *changeWorld) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	w.log("revoke-others")
	w.keptSession = keepSessionID
	return w.revokeErr
}

// Take y GiveBack registran las reglas, para comprobar el orden.
func (w *changeWorld) Take(ctx context.Context, keys ...attempts.Key) error {
	w.log("take:" + ruleNames(keys))
	for _, k := range keys {
		w.subjects = append(w.subjects, k.Subject)
		if k.Rule.Name == w.limitOn {
			return &attempts.LimitError{RetryAfter: time.Minute}
		}
	}
	return w.takeErr
}
func (w *changeWorld) GiveBack(ctx context.Context, keys ...attempts.Key) error {
	w.log("back:" + ruleNames(keys))
	return w.backErr
}

func (w *changeWorld) Reset(ctx context.Context, key attempts.Key) error {
	w.log("reset:" + key.Rule.Name)
	return nil
}

func ruleNames(keys []attempts.Key) string {
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Rule.Name)
	}
	return strings.Join(names, "+")
}

func newChangeWorld() *changeWorld {
	return &changeWorld{user: &domain.User{
		ID: uuid.New(), Email: oldEmail, FirstName: "Ana", LastName: "Pérez",
		Role: domain.RoleUser, IsActive: true, PasswordHash: "hashed:" + currentPlain,
	}}
}

var changeNow = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)

func (w *changeWorld) service() *userService {
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			w.log("find")
			if id != w.user.ID {
				return nil, domain.ErrUserNotFound
			}
			cp := *w.user
			return &cp, nil
		},
		existsByEmailFunc: func(ctx context.Context, email string) (bool, error) {
			w.log("exists")
			return w.taken, nil
		},
		changeEmailFunc: func(ctx context.Context, id uuid.UUID, email string, at time.Time) error {
			w.log("change")
			w.savedEmail, w.savedAt = email, at
			return w.changeErr
		},
		updateFunc: func(ctx context.Context, u *domain.User) error {
			w.log("update")
			return nil
		},
	}
	svc := NewUserService(repo, &stubPasswordHasher{}, &stubStarter{}, w, w, w, nil, nil, w, w).(*userService)
	svc.now = func() time.Time { return changeNow }
	return svc
}

// currentSession es la sesión con la que llegan las peticiones de self.
var currentSession = uuid.MustParse("55555555-5555-5555-5555-555555555555")

func (w *changeWorld) self() in.Actor {
	return in.Actor{ID: w.user.ID, Role: w.user.Role, SessionID: currentSession}
}

func (w *changeWorld) request(actor in.Actor, newEmail, password string) error {
	return w.service().RequestEmailChange(context.Background(), actor, in.RequestEmailChangeCommand{
		UserID: w.user.ID, NewEmail: newEmail, CurrentPassword: password, ClientIP: testIP,
	})
}

func (w *changeWorld) confirm(actor in.Actor) error {
	return w.service().ConfirmEmailChange(context.Background(), actor, in.ConfirmEmailChangeCommand{UserID: w.user.ID, Code: "123456", ClientIP: testIP})
}

func (w *changeWorld) assertCalls(t *testing.T, want string) {
	t.Helper()
	if got := strings.Join(w.calls, ","); got != want {
		t.Fatalf("expected calls %q, got %q", want, got)
	}
}

// --- Acceso (C1, C12) ---

func TestEmailChange_OnlySelf(t *testing.T) {
	actors := map[string]in.Actor{
		"otro usuario": {ID: uuid.New(), Role: domain.RoleUser},
		"admin":        {ID: uuid.New(), Role: domain.RoleAdmin},
		"sin ID":       {Role: domain.RoleAdmin},
	}
	for name, actor := range actors {
		t.Run(name, func(t *testing.T) {
			w := newChangeWorld()
			if err := w.request(actor, pendingEmail, currentPlain); !errors.Is(err, domain.ErrUserNotFound) {
				t.Fatalf("request: expected ErrUserNotFound, got %v", err)
			}
			if err := w.confirm(actor); !errors.Is(err, domain.ErrUserNotFound) {
				t.Fatalf("confirm: expected ErrUserNotFound, got %v", err)
			}
			w.assertCalls(t, "")
		})
	}
}

func TestEmailChange_AdminCanChangeTheirOwn(t *testing.T) {
	w := newChangeWorld()
	w.user.Role = domain.RoleAdmin
	if err := w.request(w.self(), pendingEmail, currentPlain); err != nil {
		t.Fatalf("request returned error: %v", err)
	}
	if err := w.confirm(w.self()); err != nil {
		t.Fatalf("confirm returned error: %v", err)
	}
}

func TestEmailChange_InactiveOrDeletedUser(t *testing.T) {
	deleted := changeNow
	cases := map[string]func(u *domain.User){
		"inactivo":  func(u *domain.User) { u.IsActive = false },
		"eliminado": func(u *domain.User) { u.DeletedAt = &deleted },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			w := newChangeWorld()
			mutate(w.user)
			if err := w.request(w.self(), pendingEmail, currentPlain); !errors.Is(err, domain.ErrUserNotFound) {
				t.Fatalf("request: expected ErrUserNotFound, got %v", err)
			}
			if err := w.confirm(w.self()); !errors.Is(err, domain.ErrUserNotFound) {
				t.Fatalf("confirm: expected ErrUserNotFound, got %v", err)
			}
			w.assertCalls(t, "find,find")
		})
	}
}

// --- RequestEmailChange ---

func TestRequestEmailChange_FreeAndTakenDifferOnlyInDelivery(t *testing.T) {
	for _, taken := range []bool{false, true} {
		w := newChangeWorld()
		w.taken = taken

		if err := w.request(w.self(), " Nueva@Ejemplo.co ", currentPlain); err != nil {
			t.Fatalf("taken=%v: expected nil, got %v", taken, err)
		}
		// Sin "change" ni "update": pedir el cambio no toca al usuario (C3).
		w.assertCalls(t, "find,take:password.user,password,back:password.user,take:code_request.account+code_request.ip,exists,start")
		if w.startedEmail != pendingEmail || w.delivered == taken {
			t.Fatalf("taken=%v: got email=%q deliver=%v", taken, w.startedEmail, w.delivered)
		}
	}
}

func TestRequestEmailChange_TooSoon_SameForFreeAndTaken(t *testing.T) {
	for _, taken := range []bool{false, true} {
		w := newChangeWorld()
		w.taken, w.startErr = taken, domain.ErrEmailChangeTooSoon
		if err := w.request(w.self(), pendingEmail, currentPlain); !errors.Is(err, domain.ErrEmailChangeTooSoon) {
			t.Fatalf("taken=%v: expected ErrEmailChangeTooSoon, got %v", taken, err)
		}
	}
}

// La contraseña se revisa primero: con una incorrecta ni siquiera un correo
// inválido cambia la respuesta (C2).
func TestRequestEmailChange_WrongPassword_StopsBeforeLookingAtTheEmail(t *testing.T) {
	for _, newEmail := range []string{pendingEmail, "no-es-un-correo"} {
		w := newChangeWorld()
		if err := w.request(w.self(), newEmail, "otra frase distinta"); !errors.Is(err, domain.ErrInvalidPassword) {
			t.Fatalf("expected ErrInvalidPassword, got %v", err)
		}
		w.assertCalls(t, "find,take:password.user,password")
	}
}

func TestRequestEmailChange_InvalidOrSameEmail(t *testing.T) {
	for _, newEmail := range []string{"no-es-un-correo", "ANTERIOR@ejemplo.co"} {
		w := newChangeWorld()
		var ve *domain.ValidationError
		if err := w.request(w.self(), newEmail, currentPlain); !errors.As(err, &ve) || ve.Fields["new_email"] == "" {
			t.Fatalf("%q: expected a new_email error, got %v", newEmail, err)
		}
		w.assertCalls(t, "find,take:password.user,password,back:password.user")
	}
}

// --- ConfirmEmailChange ---

func TestConfirmEmailChange_SavesProvenEmailThenNotifiesPreviousOne(t *testing.T) {
	w := newChangeWorld()

	if err := w.confirm(w.self()); err != nil {
		t.Fatalf("ConfirmEmailChange returned error: %v", err)
	}

	w.assertCalls(t, "find,take:code_confirm.account+code_confirm.ip,confirm,back:code_confirm.account+code_confirm.ip,revoke-others,change,notice")
	if w.savedEmail != pendingEmail || !w.savedAt.Equal(changeNow) {
		t.Fatalf("expected the proven email verified now, got %q at %v", w.savedEmail, w.savedAt)
	}
	if w.keptSession != currentSession {
		t.Fatalf("expected the current session to be kept, got %v", w.keptSession)
	}
	if w.noticeTo != oldEmail {
		t.Fatalf("expected the notice to go to the previous email, got %q", w.noticeTo)
	}
}

func TestConfirmEmailChange_Failures(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name  string
		setup func(w *changeWorld)
		want  error
		calls string
	}{
		{"código inválido", func(w *changeWorld) { w.confirmErr = domain.ErrInvalidEmailCode }, domain.ErrInvalidEmailCode, "find,take:code_confirm.account+code_confirm.ip,confirm"},
		{"correo ocupado entretanto", func(w *changeWorld) { w.changeErr = domain.ErrEmailTaken }, domain.ErrInvalidEmailCode, "find,take:code_confirm.account+code_confirm.ip,confirm,back:code_confirm.account+code_confirm.ip,revoke-others,change"},
		{"no se pudieron cerrar las demás sesiones", func(w *changeWorld) { w.revokeErr = boom }, boom, "find,take:code_confirm.account+code_confirm.ip,confirm,back:code_confirm.account+code_confirm.ip,revoke-others"},
		{"falla de la base", func(w *changeWorld) { w.changeErr = boom }, boom, "find,take:code_confirm.account+code_confirm.ip,confirm,back:code_confirm.account+code_confirm.ip,revoke-others,change"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newChangeWorld()
			tc.setup(w)
			err := w.confirm(w.self())
			if !errors.Is(err, tc.want) || errors.Is(err, domain.ErrEmailTaken) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			w.assertCalls(t, tc.calls) // nunca avisa si no hubo cambio
		})
	}
}

func TestConfirmEmailChange_NoticeFails_StillNilAndLogsOnlyTheID(t *testing.T) {
	w := newChangeWorld()
	w.noticeErr = errors.New("rechazado: " + oldEmail + " -> " + pendingEmail)

	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if err := w.confirm(w.self()); err != nil {
		t.Fatalf("expected nil once the email changed, got %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, w.user.ID.String()) || strings.Contains(out, "@") {
		t.Fatalf("expected a log line with the ID and no email, got %q", out)
	}
}
