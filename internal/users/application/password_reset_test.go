package application

import (
	"bytes"
	"context"
	"errors"
	"log"
	"reflect"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

const (
	resetEmail    = "olvido@ejemplo.co"
	resetRawEmail = " Olvido@Ejemplo.co "
	resetIP       = "2001:db8:1:2:3:4:5:6"
)

// resetWorld registra en orden las llamadas a los puertos de salida de la
// recuperación de contraseña.
type resetWorld struct {
	user  *domain.User
	calls []string
	keys  []attempts.Key

	takeErr, findErr, startErr          error
	checkErr, hashErr, spendErr, setErr error
	giveBackErr, noticeErr              error
	revokeErrs                          [2]error // primer y segundo cierre
	resetErrs                           map[string]error

	startedID    uuid.UUID
	startedEmail string

	codeID             uuid.UUID
	givenBack, resets  []attempts.Key
	checkedID, spentID uuid.UUID
	checkedEmail       string
	checkedCode        string
	hashed             string
	setID              uuid.UUID
	setHash            string
	setAt              time.Time
	revokedIDs         []uuid.UUID
	noticedTo          string

	afterSet func()            // corre cuando SetPassword termina bien
	ctxs     []context.Context // de RevokeAll, Reset y el aviso, en orden
}

func newResetWorld() *resetWorld {
	return &resetWorld{codeID: uuid.New(), user: &domain.User{
		ID: uuid.New(), Email: resetEmail, FirstName: "Ana", LastName: "Pérez",
		Role: domain.RoleUser, IsActive: true,
	}}
}

func (w *resetWorld) log(c string) { w.calls = append(w.calls, c) }

func (w *resetWorld) Take(ctx context.Context, keys ...attempts.Key) error {
	w.log("take:" + ruleNames(keys))
	w.keys = append(w.keys, keys...)
	return w.takeErr
}
func (w *resetWorld) GiveBack(ctx context.Context, keys ...attempts.Key) error {
	w.log("back:" + ruleNames(keys))
	w.givenBack = append(w.givenBack, keys...)
	return w.giveBackErr
}
func (w *resetWorld) Reset(ctx context.Context, key attempts.Key) error {
	w.log("reset:" + key.Rule.Name)
	w.ctxs = append(w.ctxs, ctx)
	w.resets = append(w.resets, key)
	return w.resetErrs[key.Rule.Name]
}

func (w *resetWorld) Start(ctx context.Context, userID uuid.UUID, email string) error {
	w.log("start")
	w.startedID, w.startedEmail = userID, email
	return w.startErr
}
func (w *resetWorld) Check(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error) {
	w.log("check")
	w.checkedID, w.checkedEmail, w.checkedCode = userID, email, code
	if w.checkErr != nil {
		return uuid.Nil, w.checkErr
	}
	return w.codeID, nil
}
func (w *resetWorld) Spend(ctx context.Context, codeID uuid.UUID) error {
	w.log("spend")
	w.spentID = codeID
	return w.spendErr
}
func (w *resetWorld) SendPasswordChangedNotice(ctx context.Context, to string) error {
	w.log("notice")
	w.ctxs = append(w.ctxs, ctx)
	w.noticedTo = to
	return w.noticeErr
}

func (w *resetWorld) Hash(plain string) (string, error) {
	w.log("hash")
	w.hashed = plain
	if w.hashErr != nil {
		return "", w.hashErr
	}
	return resetHash, nil
}
func (w *resetWorld) RevokeAll(ctx context.Context, userID uuid.UUID) error {
	w.log("revoke-all")
	w.ctxs = append(w.ctxs, ctx)
	w.revokedIDs = append(w.revokedIDs, userID)
	if n := len(w.revokedIDs); n <= len(w.revokeErrs) {
		return w.revokeErrs[n-1]
	}
	return nil
}
func (w *resetWorld) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	return errors.New("unexpected RevokeOthers")
}

func (w *resetWorld) service() in.UserService {
	repo := &stubUserRepository{
		findByEmailFunc: func(ctx context.Context, email string) (*domain.User, error) {
			w.log("find")
			if w.findErr != nil {
				return nil, w.findErr
			}
			if email != w.user.Email {
				return nil, domain.ErrUserNotFound
			}
			cp := *w.user
			return &cp, nil
		},
		setPasswordFunc: func(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error {
			w.log("set")
			w.setID, w.setHash, w.setAt = id, hash, verifiedAt
			if w.setErr == nil && w.afterSet != nil {
				w.afterSet()
			}
			return w.setErr
		},
	}
	svc := NewUserService(repo, w, &stubStarter{}, nil, nil, nil, w, w, w, w)
	svc.(*userService).now = func() time.Time { return resetNow }
	return svc
}

func (w *resetWorld) request(email string) error {
	return w.service().RequestPasswordReset(context.Background(), in.RequestPasswordResetCommand{
		Email: email, ClientIP: resetIP,
	})
}

func (w *resetWorld) assertCalls(t *testing.T, want string) {
	t.Helper()
	if got := strings.Join(w.calls, ","); got != want {
		t.Fatalf("expected calls %q, got %q", want, got)
	}
}

// expectNoLog falla si la prueba escribe algo en el log (C11).
func expectNoLog(t *testing.T) {
	t.Helper()
	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() {
		log.SetOutput(prev)
		log.SetFlags(prevFlags)
		if buf.Len() != 0 {
			t.Errorf("expected no log output, got %q", buf.String())
		}
	})
}

const (
	resetTake   = "take:code_request.account+code_request.ip"
	resetLookup = resetTake + ",find"
)

func resetKeys() []attempts.Key {
	return []attempts.Key{
		attempts.CodeRequestAccount.For(attempts.EmailSubject(resetEmail)),
		attempts.CodeRequestIP.For(attempts.IPSubject(resetIP)),
	}
}

func TestRequestPasswordReset_SendsACodeToTheNormalizedEmail(t *testing.T) {
	expectNoLog(t)
	w := newResetWorld()

	if err := w.request(resetRawEmail); err != nil {
		t.Fatalf("RequestPasswordReset returned error: %v", err)
	}

	w.assertCalls(t, resetLookup+",start")
	if w.startedID != w.user.ID || w.startedEmail != resetEmail {
		t.Fatalf("unexpected Start arguments: %v %q", w.startedID, w.startedEmail)
	}
	if !reflect.DeepEqual(w.keys, resetKeys()) {
		t.Fatalf("expected keys %v, got %v", resetKeys(), w.keys)
	}
}

// Ninguno de estos casos se distingue de un envío (C2).
func TestRequestPasswordReset_NothingToSend_ReturnsNilWithTheSameCounting(t *testing.T) {
	deleted := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		setup func(w *resetWorld)
		calls string
	}{
		{"desconocido", func(w *resetWorld) { w.findErr = domain.ErrUserNotFound }, resetLookup},
		{"inactivo", func(w *resetWorld) { w.user.IsActive = false }, resetLookup},
		{"eliminado", func(w *resetWorld) { w.user.DeletedAt = &deleted }, resetLookup},
		{"en espera", func(w *resetWorld) { w.startErr = domain.ErrPasswordResetTooSoon }, resetLookup + ",start"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectNoLog(t)
			w := newResetWorld()
			tc.setup(w)
			if err := w.request(resetRawEmail); err != nil {
				t.Fatalf("expected nil, got %v", err)
			}
			w.assertCalls(t, tc.calls)
			if !reflect.DeepEqual(w.keys, resetKeys()) {
				t.Fatalf("expected keys %v, got %v", resetKeys(), w.keys)
			}
		})
	}
}

func TestRequestPasswordReset_LimitReached_DoesNotLookForTheUser(t *testing.T) {
	for _, email := range []string{resetEmail, "desconocido@ejemplo.co"} {
		expectNoLog(t)
		w := newResetWorld()
		w.takeErr = &attempts.LimitError{RetryAfter: time.Minute}

		var limit *attempts.LimitError
		if err := w.request(email); !errors.As(err, &limit) {
			t.Fatalf("%q: expected a LimitError, got %v", email, err)
		}
		w.assertCalls(t, resetTake)
	}
}

func TestRequestPasswordReset_InvalidEmail_TouchesNothing(t *testing.T) {
	for _, email := range []string{"", "no-es-un-correo"} {
		expectNoLog(t)
		w := newResetWorld()

		var ve *domain.ValidationError
		if err := w.request(email); !errors.As(err, &ve) || ve.Fields["email"] == "" {
			t.Fatalf("%q: expected an email error, got %v", email, err)
		}
		w.assertCalls(t, "")
	}
}

func TestRequestPasswordReset_InfrastructureErrors_Propagate(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name  string
		setup func(w *resetWorld)
		calls string
	}{
		{"limitador", func(w *resetWorld) { w.takeErr = boom }, resetTake},
		{"búsqueda", func(w *resetWorld) { w.findErr = boom }, resetLookup},
		{"envío del código", func(w *resetWorld) { w.startErr = boom }, resetLookup + ",start"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectNoLog(t)
			w := newResetWorld()
			tc.setup(w)
			if err := w.request(resetEmail); !errors.Is(err, boom) {
				t.Fatalf("expected the infra error, got %v", err)
			}
			w.assertCalls(t, tc.calls)
		})
	}
}

const (
	resetCode   = "482913"
	resetHash   = "hash-ficticio-de-prueba"
	chosenPlain = "rio-cometa-azul-9"

	confirmTake  = "take:code_confirm.account+code_confirm.ip"
	confirmCheck = confirmTake + ",find,check"
	confirmBack  = confirmCheck + ",back:code_confirm.account+code_confirm.ip"
	confirmSpend = confirmBack + ",hash,spend"
	confirmSet   = confirmSpend + ",revoke-all,set"
	confirmAll   = confirmSet + ",revoke-all,reset:login.email,reset:login.email_ip,notice"
)

var resetNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func confirmKeys(email string) []attempts.Key {
	return []attempts.Key{
		attempts.CodeConfirmAccount.For(attempts.EmailSubject(email)),
		attempts.CodeConfirmIP.For(attempts.IPSubject(resetIP)),
	}
}

func (w *resetWorld) confirm(email, plain string) error {
	return w.service().ResetPassword(context.Background(), in.ResetPasswordCommand{
		Email: email, Code: resetCode, NewPassword: plain, ClientIP: resetIP,
	})
}

func assertFields(t *testing.T, err error, want ...string) map[string]string {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected a ValidationError, got %v", err)
	}
	if len(ve.Fields) != len(want) {
		t.Fatalf("expected fields %v, got %v", want, ve.Fields)
	}
	for _, f := range want {
		if ve.Fields[f] == "" {
			t.Fatalf("expected fields %v, got %v", want, ve.Fields)
		}
	}
	return ve.Fields
}

func TestResetPassword_ChangesThePasswordInOrder(t *testing.T) {
	expectNoLog(t)
	w := newResetWorld()

	if err := w.confirm(resetRawEmail, chosenPlain); err != nil {
		t.Fatalf("ResetPassword returned error: %v", err)
	}

	w.assertCalls(t, confirmAll)
	if !reflect.DeepEqual(w.keys, confirmKeys(resetEmail)) || !reflect.DeepEqual(w.givenBack, w.keys) {
		t.Fatalf("unexpected keys: taken %v, given back %v", w.keys, w.givenBack)
	}
	if w.checkedID != w.user.ID || w.checkedEmail != resetEmail || w.checkedCode != resetCode {
		t.Fatalf("unexpected Check arguments: %v %q %q", w.checkedID, w.checkedEmail, w.checkedCode)
	}
	if w.hashed != chosenPlain || w.spentID != w.codeID {
		t.Fatalf("unexpected Hash or Spend arguments: %q %v", w.hashed, w.spentID)
	}
	if w.setID != w.user.ID || w.setHash != resetHash || !w.setAt.Equal(resetNow) {
		t.Fatalf("unexpected SetPassword arguments: %v %q %v", w.setID, w.setHash, w.setAt)
	}
	if !reflect.DeepEqual(w.revokedIDs, []uuid.UUID{w.user.ID, w.user.ID}) {
		t.Fatalf("expected the user's sessions revoked twice, got %v", w.revokedIDs)
	}
	if w.noticedTo != w.user.Email {
		t.Fatalf("expected the notice to %q, got %q", w.user.Email, w.noticedTo)
	}
}

// Los datos inválidos no tocan ningún puerto, y la respuesta no depende de
// si el correo está registrado (C4).
func TestResetPassword_InvalidData_TouchesNothing(t *testing.T) {
	weak := map[string]string{
		"corta": "rio-cometa",
		"larga": strings.Repeat("x", domain.PasswordMaxBytes+1),
		"común": "unbelievable",
	}
	for name, plain := range weak {
		t.Run(name, func(t *testing.T) {
			expectNoLog(t)
			var got []map[string]string
			for _, email := range []string{resetEmail, "desconocido@ejemplo.co"} {
				w := newResetWorld()
				got = append(got, assertFields(t, w.confirm(email, plain), "new_password"))
				w.assertCalls(t, "")
			}
			if !reflect.DeepEqual(got[0], got[1]) {
				t.Fatalf("responses differ: %v vs %v", got[0], got[1])
			}
		})
	}

	t.Run("con la parte local del correo", func(t *testing.T) {
		expectNoLog(t)
		var got []map[string]string
		// El primero está registrado y el segundo no.
		for _, local := range []string{"olvido", "nadie1"} {
			w := newResetWorld()
			err := w.confirm(local+"@ejemplo.co", "cometa-"+local+"-azul")
			got = append(got, assertFields(t, err, "new_password"))
			w.assertCalls(t, "")
		}
		if !reflect.DeepEqual(got[0], got[1]) {
			t.Fatalf("responses differ: %v vs %v", got[0], got[1])
		}
	})

	t.Run("correo inválido", func(t *testing.T) {
		expectNoLog(t)
		for _, email := range []string{"", "no-es-un-correo"} {
			w := newResetWorld()
			assertFields(t, w.confirm(email, chosenPlain), "email")
			assertFields(t, w.confirm(email, "rio-cometa"), "email", "new_password")
			w.assertCalls(t, "")
		}
	})
}

// La política que depende del nombre solo se le responde a quien mostró un
// código correcto, y no lo gasta (C4).
func TestResetPassword_PasswordWithTheUsersName(t *testing.T) {
	for _, plain := range []string{"cometa-ana-azul", "cometa-pérez-azul"} {
		t.Run(plain, func(t *testing.T) {
			expectNoLog(t)

			wrong := newResetWorld()
			wrong.checkErr = domain.ErrInvalidResetCode
			if err := wrong.confirm(resetEmail, plain); !errors.Is(err, domain.ErrInvalidResetCode) {
				t.Fatalf("expected ErrInvalidResetCode, got %v", err)
			}
			wrong.assertCalls(t, confirmCheck)

			right := newResetWorld()
			assertFields(t, right.confirm(resetEmail, plain), "new_password")
			right.assertCalls(t, confirmBack)
		})
	}
}

// Ninguna de estas fallas se distingue de otra (C3).
func TestResetPassword_CodeAndUserFailures_AreTheSame(t *testing.T) {
	deleted := resetNow.Add(-time.Hour)
	cases := []struct {
		name  string
		setup func(w *resetWorld)
		calls string
	}{
		{"desconocido", func(w *resetWorld) { w.findErr = domain.ErrUserNotFound }, confirmTake + ",find"},
		{"inactivo", func(w *resetWorld) { w.user.IsActive = false }, confirmTake + ",find"},
		{"eliminado", func(w *resetWorld) { w.user.DeletedAt = &deleted }, confirmTake + ",find"},
		{"código incorrecto", func(w *resetWorld) { w.checkErr = domain.ErrInvalidResetCode }, confirmCheck},
		{"código gastado por otra petición", func(w *resetWorld) { w.spendErr = domain.ErrInvalidResetCode }, confirmSpend},
		{"desactivado entre medio", func(w *resetWorld) { w.setErr = domain.ErrUserNotFound }, confirmSet},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectNoLog(t)
			w := newResetWorld()
			tc.setup(w)
			if err := w.confirm(resetRawEmail, chosenPlain); !errors.Is(err, domain.ErrInvalidResetCode) {
				t.Fatalf("expected ErrInvalidResetCode, got %v", err)
			}
			w.assertCalls(t, tc.calls)
			if !reflect.DeepEqual(w.keys, confirmKeys(resetEmail)) {
				t.Fatalf("expected keys %v, got %v", confirmKeys(resetEmail), w.keys)
			}
		})
	}
}

func TestResetPassword_LimitReached_DoesNotLookForTheUser(t *testing.T) {
	for _, email := range []string{resetEmail, "desconocido@ejemplo.co"} {
		expectNoLog(t)
		w := newResetWorld()
		w.takeErr = &attempts.LimitError{RetryAfter: time.Minute}

		var limit *attempts.LimitError
		if err := w.confirm(email, chosenPlain); !errors.As(err, &limit) {
			t.Fatalf("%q: expected a LimitError, got %v", email, err)
		}
		w.assertCalls(t, confirmTake)
	}
}

// Una falla antes de guardar se propaga y detiene todo. La del primer cierre
// de sesiones deja la contraseña como estaba (C7).
func TestResetPassword_ErrorsBeforeTheChange_Propagate(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name  string
		setup func(w *resetWorld)
		calls string
	}{
		{"limitador", func(w *resetWorld) { w.takeErr = boom }, confirmTake},
		{"búsqueda", func(w *resetWorld) { w.findErr = boom }, confirmTake + ",find"},
		{"validación del código", func(w *resetWorld) { w.checkErr = boom }, confirmCheck},
		{"hash", func(w *resetWorld) { w.hashErr = boom }, confirmBack + ",hash"},
		{"gasto del código", func(w *resetWorld) { w.spendErr = boom }, confirmSpend},
		{"cierre de sesiones", func(w *resetWorld) { w.revokeErrs[0] = boom }, confirmSpend + ",revoke-all"},
		{"escritura", func(w *resetWorld) { w.setErr = boom }, confirmSet},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectNoLog(t)
			w := newResetWorld()
			tc.setup(w)
			if err := w.confirm(resetEmail, chosenPlain); !errors.Is(err, boom) {
				t.Fatalf("expected the infra error, got %v", err)
			}
			w.assertCalls(t, tc.calls)
		})
	}
}

// Si el cliente se desconecta justo después del cambio, lo que sigue se hace
// igual. El primer cierre, anterior al cambio, sí usa el ctx de la petición.
func TestResetPassword_ClientGoneAfterTheChange_StillFinishes(t *testing.T) {
	expectNoLog(t)
	w := newResetWorld()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w.afterSet = cancel

	err := w.service().ResetPassword(ctx, in.ResetPasswordCommand{
		Email: resetEmail, Code: resetCode, NewPassword: chosenPlain, ClientIP: resetIP,
	})
	if err != nil {
		t.Fatalf("ResetPassword returned error: %v", err)
	}

	w.assertCalls(t, confirmAll)
	if ctx.Err() == nil {
		t.Fatal("expected the request context to be canceled")
	}
	// revoke-all, revoke-all, reset, reset, notice.
	if len(w.ctxs) != 5 || w.ctxs[0] != ctx {
		t.Fatalf("expected the first RevokeAll to get the request context, got %v", w.ctxs)
	}
	for i, got := range w.ctxs[1:] {
		if got.Err() != nil {
			t.Errorf("call %d after the change got a canceled context: %v", i+1, got.Err())
		}
	}
}

// Con la contraseña ya cambiada, ninguna falla convierte la respuesta en
// error ni impide lo que sigue, y el log no lleva datos personales (C11).
func TestResetPassword_FailuresAfterTheChange_AreLoggedWithoutPersonalData(t *testing.T) {
	boom := errors.New("boom " + resetEmail + " " + resetCode + " " + chosenPlain + " " + resetHash)
	giveBack := func(w *resetWorld) { w.giveBackErr = boom }
	revoke := func(w *resetWorld) { w.revokeErrs[1] = boom }
	resetByEmail := func(w *resetWorld) { w.resetErrs[attempts.LoginEmail.Name] = boom }
	resetByEmailIP := func(w *resetWorld) { w.resetErrs[attempts.LoginEmailIP.Name] = boom }
	notice := func(w *resetWorld) { w.noticeErr = boom }

	cases := []struct {
		name   string
		setups []func(w *resetWorld)
		logged []string // "ID" se reemplaza por el ID del usuario
	}{
		{"devolver el intento", []func(*resetWorld){giveBack}, []string{"code_confirm.account", "code_confirm.ip"}},
		{"segundo cierre", []func(*resetWorld){revoke}, []string{"ID"}},
		{"reinicio por correo", []func(*resetWorld){resetByEmail}, []string{"login.email\n"}},
		{"reinicio por correo e IP", []func(*resetWorld){resetByEmailIP}, []string{"login.email_ip"}},
		{"aviso", []func(*resetWorld){notice}, []string{"ID"}},
		{"todo junto", []func(*resetWorld){giveBack, revoke, resetByEmail, resetByEmailIP, notice},
			[]string{"code_confirm.account", "code_confirm.ip", "login.email\n", "login.email_ip", "ID"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(prev) })

			w := newResetWorld()
			w.resetErrs = map[string]error{}
			for _, setup := range tc.setups {
				setup(w)
			}
			if err := w.confirm(resetRawEmail, chosenPlain); err != nil {
				t.Fatalf("expected nil, got %v", err)
			}
			w.assertCalls(t, confirmAll)

			out := buf.String()
			for _, want := range tc.logged {
				want = strings.ReplaceAll(want, "ID", w.user.ID.String())
				if !strings.Contains(out, want) {
					t.Errorf("expected the log to mention %q, got %q", want, out)
				}
			}
			lower := strings.ToLower(out)
			for _, private := range []string{resetEmail, resetCode, chosenPlain, resetHash, "boom", resetIP} {
				if strings.Contains(lower, private) {
					t.Errorf("the log contains %q: %q", private, out)
				}
			}
		})
	}
}

// Se reinician las mismas claves que Login arma en auth, y no la de la IP
// (C10).
func TestResetPassword_ResetsTheLoginLimitsOfThatEmail(t *testing.T) {
	expectNoLog(t)
	w := newResetWorld()
	if err := w.confirm(resetRawEmail, chosenPlain); err != nil {
		t.Fatalf("ResetPassword returned error: %v", err)
	}

	// Igual que authService.Login, a partir de lo que escribe la persona.
	email, ip := attempts.EmailSubject(resetRawEmail), attempts.IPSubject(resetIP)
	want := []attempts.Key{attempts.LoginEmail.For(email), attempts.LoginEmailIP.For(email, ip)}
	if !reflect.DeepEqual(w.resets, want) {
		t.Fatalf("expected resets %v, got %v", want, w.resets)
	}
}
