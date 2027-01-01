package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/application"
	"finanzas-api/internal/users/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Estas pruebas pasan por el router real y el servicio real de application;
// solo los puertos de salida son dobles.

const (
	resetPath        = "/api/v1/password-reset"
	resetConfirmPath = "/api/v1/password-reset/confirm"

	resetUserEmail    = "olvido@ejemplo.co"
	resetUnknownEmail = "nadie@ejemplo.co"
	resetOldHash      = "hash-anterior-ficticio"
	resetNewPlain     = "rio-cometa-azul-9"
)

func resetRequestBody(email string) string { return `{"email":"` + email + `"}` }

func resetConfirmBody(email, plain string) string {
	return `{"email":"` + email + `","code":"123456","new_password":"` + plain + `"}`
}

// resetPorts implementa los puertos de salida de la recuperación. El usuario
// registrado es memUserRepository.user.
type resetPorts struct {
	memUserRepository
	takeErr, startErr, checkErr, spendErr, revokeErr error
	deactivateOnSpend                                bool
	sent, notices                                    int
	subjects                                         []string
}

func newResetPorts() *resetPorts {
	return &resetPorts{memUserRepository: memUserRepository{user: &domain.User{
		ID: uuid.New(), Email: resetUserEmail, PasswordHash: resetOldHash,
		FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser, IsActive: true,
	}}}
}

func (p *resetPorts) Start(ctx context.Context, userID uuid.UUID, email string) error {
	if p.startErr == nil {
		p.sent++
	}
	return p.startErr
}
func (p *resetPorts) Check(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error) {
	return uuid.New(), p.checkErr
}
func (p *resetPorts) Spend(ctx context.Context, codeID uuid.UUID) error {
	if p.deactivateOnSpend {
		p.user.IsActive = false
	}
	return p.spendErr
}
func (p *resetPorts) SendPasswordChangedNotice(ctx context.Context, to string) error {
	p.notices++
	return nil
}
func (p *resetPorts) RevokeAll(ctx context.Context, userID uuid.UUID) error { return p.revokeErr }
func (p *resetPorts) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	return errors.New("unexpected RevokeOthers")
}
func (p *resetPorts) Take(ctx context.Context, keys ...attempts.Key) error {
	for _, k := range keys {
		p.subjects = append(p.subjects, k.Subject)
	}
	return p.takeErr
}
func (p *resetPorts) GiveBack(ctx context.Context, keys ...attempts.Key) error { return nil }
func (p *resetPorts) Reset(ctx context.Context, key attempts.Key) error        { return nil }

// post envía la petición sin identidad. El guard rechaza todo: si una ruta
// lo usara, respondería 401.
func (p *resetPorts) post(path, body string) *httptest.ResponseRecorder {
	svc := application.NewUserService(p, fakeHasher{}, noopStarter{}, nil, nil, nil, p, p, p, p)
	r := gin.New()
	SetupUserRoutes(r, NewUserHandler(svc), func(roles ...string) gin.HandlerFunc {
		return func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

// assertSameResponse compara estado, cabeceras y cuerpo byte a byte.
func assertSameResponse(t *testing.T, want, got *httptest.ResponseRecorder) {
	t.Helper()
	if got.Code != want.Code || got.Body.String() != want.Body.String() || !reflect.DeepEqual(got.Header(), want.Header()) {
		t.Fatalf("responses differ: %d %v %s vs %d %v %s",
			want.Code, want.Header(), want.Body, got.Code, got.Header(), got.Body)
	}
}

func assertResponse(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || w.Body.String() != body {
		t.Fatalf("expected %d %s, got %d %s", status, body, w.Code, w.Body)
	}
}

func assertResponseFields(t *testing.T, w *httptest.ResponseRecorder, count int, names ...string) {
	t.Helper()
	var resp struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if w.Code != 422 || len(resp.Error.Fields) != count {
		t.Fatalf("expected 422 with %d fields, got %d: %s", count, w.Code, w.Body)
	}
	for _, name := range names {
		if resp.Error.Fields[name] == "" {
			t.Fatalf("expected the field %q, got %s", name, w.Body)
		}
	}
}

// C2: el 202 no dice si el correo tiene un usuario.
func TestRequestPasswordReset_AlwaysTheSameResponse(t *testing.T) {
	registered := newResetPorts()
	want := registered.post(resetPath, resetRequestBody(resetUserEmail))
	assertResponse(t, want, 202,
		`{"message":"Si el correo tiene un usuario, te enviamos un código para cambiar la contraseña."}`)
	if registered.sent != 1 {
		t.Fatalf("expected one code sent, got %d", registered.sent)
	}

	deleted := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name, email string
		setup       func(p *resetPorts)
	}{
		{"desconocido", resetUnknownEmail, func(p *resetPorts) {}},
		{"inactivo", resetUserEmail, func(p *resetPorts) { p.user.IsActive = false }},
		{"eliminado", resetUserEmail, func(p *resetPorts) { p.user.DeletedAt = &deleted }},
		{"en espera", resetUserEmail, func(p *resetPorts) { p.startErr = domain.ErrPasswordResetTooSoon }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newResetPorts()
			tc.setup(p)
			assertSameResponse(t, want, p.post(resetPath, resetRequestBody(tc.email)))
			if p.sent != 0 {
				t.Fatalf("expected nothing sent, got %d", p.sent)
			}
		})
	}
}

// C3: ninguna falla de código o de usuario se distingue de otra. Check
// devuelve ErrInvalidResetCode también si el código venció, ya se usó, se
// agotó o está mal formado.
func TestResetPassword_AllCodeAndUserFailuresHaveTheSameResponse(t *testing.T) {
	wrongCode := newResetPorts()
	wrongCode.checkErr = domain.ErrInvalidResetCode
	want := wrongCode.post(resetConfirmPath, resetConfirmBody(resetUserEmail, resetNewPlain))
	assertResponse(t, want, 400,
		`{"error":{"code":"invalid_code","message":"El código no es válido o ya venció. Pide uno nuevo."}}`)

	deleted := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name, email string
		setup       func(p *resetPorts)
	}{
		{"código incorrecto", resetUserEmail, func(p *resetPorts) { p.checkErr = domain.ErrInvalidResetCode }},
		{"gastado por otra petición", resetUserEmail, func(p *resetPorts) { p.spendErr = domain.ErrInvalidResetCode }},
		{"desconocido", resetUnknownEmail, func(p *resetPorts) {}},
		{"inactivo", resetUserEmail, func(p *resetPorts) { p.user.IsActive = false }},
		{"eliminado", resetUserEmail, func(p *resetPorts) { p.user.DeletedAt = &deleted }},
		{"desactivado entre medio", resetUserEmail, func(p *resetPorts) { p.deactivateOnSpend = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newResetPorts()
			tc.setup(p)
			assertSameResponse(t, want, p.post(resetConfirmPath, resetConfirmBody(tc.email, resetNewPlain)))
			if p.user.PasswordHash != resetOldHash || p.notices != 0 {
				t.Fatalf("expected no change, got hash %q and %d notices", p.user.PasswordHash, p.notices)
			}
		})
	}
}

// El cuerpo exacto muestra que no vuelven ni un token ni el correo.
func TestResetPassword_Success(t *testing.T) {
	p := newResetPorts()
	w := p.post(resetConfirmPath, resetConfirmBody(resetUserEmail, resetNewPlain))

	assertResponse(t, w, 200, `{"message":"Contraseña actualizada. Ya puedes entrar con la nueva."}`)
	if p.user.PasswordHash != "hashed" || p.notices != 1 {
		t.Fatalf("expected the new hash and one notice, got %q, %d", p.user.PasswordHash, p.notices)
	}
}

func TestPasswordReset_InvalidData_Returns422(t *testing.T) {
	// httpx.BindJSON nombra los campos ausentes sin guion bajo, así que el
	// de la contraseña solo se cuenta.
	cases := []struct {
		name, path, body string
		count            int
		fields           []string
	}{
		{"sin correo al pedir", resetPath, `{}`, 1, []string{"email"}},
		{"sin ningún campo", resetConfirmPath, `{}`, 3, []string{"email", "code"}},
		{"sin correo", resetConfirmPath, `{"code":"123456","new_password":"` + resetNewPlain + `"}`, 1, []string{"email"}},
		{"sin código", resetConfirmPath, `{"email":"olvido@ejemplo.co","new_password":"` + resetNewPlain + `"}`, 1, []string{"code"}},
		{"sin contraseña", resetConfirmPath, `{"email":"olvido@ejemplo.co","code":"123456"}`, 1, nil},
		{"correo inválido al pedir", resetPath, resetRequestBody("no-es-un-correo"), 1, []string{"email"}},
		{"correo inválido", resetConfirmPath, resetConfirmBody("no-es-un-correo", resetNewPlain), 1, []string{"email"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newResetPorts()
			assertResponseFields(t, p.post(tc.path, tc.body), tc.count, tc.fields...)
			if p.sent != 0 || p.user.PasswordHash != resetOldHash {
				t.Fatalf("nothing must be sent or saved, got %+v", p)
			}
		})
	}
}

func TestResetPassword_WeakPassword_SameResponseForUnknownEmail(t *testing.T) {
	registered := newResetPorts().post(resetConfirmPath, resetConfirmBody(resetUserEmail, "rio-cometa"))
	assertResponseFields(t, registered, 1, "new_password")
	assertSameResponse(t, registered,
		newResetPorts().post(resetConfirmPath, resetConfirmBody(resetUnknownEmail, "rio-cometa")))
}

// La política que depende del nombre solo se responde con un código correcto.
func TestResetPassword_PasswordWithTheUsersName(t *testing.T) {
	body := resetConfirmBody(resetUserEmail, "cometa-ana-azul")

	right := newResetPorts()
	assertResponseFields(t, right.post(resetConfirmPath, body), 1, "new_password")

	wrong := newResetPorts()
	wrong.checkErr = domain.ErrInvalidResetCode
	if w := wrong.post(resetConfirmPath, body); w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_code"`) {
		t.Fatalf("expected 400 invalid_code, got %d: %s", w.Code, w.Body)
	}
}

func TestPasswordReset_InvalidJSON_Returns400(t *testing.T) {
	for _, path := range []string{resetPath, resetConfirmPath} {
		w := newResetPorts().post(path, `not-json`)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"bad_request"`) {
			t.Errorf("%s: expected 400 bad_request, got %d: %s", path, w.Code, w.Body)
		}
	}
}

func TestPasswordReset_RateLimited_SameResponseForUnknownEmail(t *testing.T) {
	post := func(path, body string) *httptest.ResponseRecorder {
		p := newResetPorts()
		p.takeErr = &attempts.LimitError{RetryAfter: time.Minute}
		return p.post(path, body)
	}
	for path, body := range map[string]func(email string) string{
		resetPath:        resetRequestBody,
		resetConfirmPath: func(email string) string { return resetConfirmBody(email, resetNewPlain) },
	} {
		w := post(path, body(resetUserEmail))
		if w.Code != 429 || w.Header().Get("Retry-After") != "60" || !strings.Contains(w.Body.String(), `"code":"rate_limited"`) {
			t.Fatalf("%s: expected 429 with Retry-After, got %d %v: %s", path, w.Code, w.Header(), w.Body)
		}
		assertSameResponse(t, w, post(path, body(resetUnknownEmail)))
	}
}

func TestPasswordReset_InfrastructureError_Returns500WithoutDetail(t *testing.T) {
	boom := errors.New("detalle privado")
	confirm := resetConfirmBody(resetUserEmail, resetNewPlain)
	cases := []struct {
		name, path, body string
		setup            func(p *resetPorts)
	}{
		{"envío del código", resetPath, resetRequestBody(resetUserEmail), func(p *resetPorts) { p.startErr = boom }},
		{"validación del código", resetConfirmPath, confirm, func(p *resetPorts) { p.checkErr = boom }},
		{"cierre de sesiones", resetConfirmPath, confirm, func(p *resetPorts) { p.revokeErr = boom }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newResetPorts()
			tc.setup(p)
			assertResponse(t, p.post(tc.path, tc.body), 500,
				`{"error":{"code":"internal_error","message":"Ocurrió un error inesperado."}}`)
		})
	}
}

// Las dos rutas cuentan con la IP de la conexión (httptest usa 192.0.2.1).
func TestPasswordReset_PassesTheClientIP(t *testing.T) {
	for path, body := range map[string]string{
		resetPath:        resetRequestBody(resetUserEmail),
		resetConfirmPath: resetConfirmBody(resetUserEmail, resetNewPlain),
	} {
		p := newResetPorts()
		p.post(path, body)
		if !slices.Contains(p.subjects, "192.0.2.1") {
			t.Errorf("%s: expected the client IP among the counted subjects, got %v", path, p.subjects)
		}
	}
}
