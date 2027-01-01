package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/application"
	"finanzas-api/internal/users/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Estas pruebas pasan por el router real y el servicio real de application;
// solo los puertos de salida son dobles.

const (
	changeCurrent = "rio-cometa-azul"
	changePath    = "/api/v1/users/11111111-1111-1111-1111-111111111111/email-change"
	changeBody    = `{"new_email":"nueva@ejemplo.co","current_password":"rio-cometa-azul"}`
	confirmBody   = `{"code":"123456"}`
)

// changePorts implementa los puertos de salida del cambio de correo.
type changePorts struct {
	memUserRepository
	inactive              bool
	startErr, confirmErr  error
	changeErr             error
	starts, sent, notices int
	kept                  uuid.UUID
	takeErr               error
	subjects              []string
	savedEmail            string
}

func (p *changePorts) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if id != fixedUser.ID {
		return nil, domain.ErrUserNotFound
	}
	u := *fixedUser
	u.IsActive = !p.inactive
	u.PasswordHash = "hashed:" + changeCurrent
	return &u, nil
}
func (p *changePorts) ChangeEmail(ctx context.Context, id uuid.UUID, email string, at time.Time) error {
	if p.changeErr == nil {
		p.savedEmail = email
	}
	return p.changeErr
}
func (p *changePorts) Matches(plain, hash string) bool { return hash == "hashed:"+plain }
func (p *changePorts) Start(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error {
	p.starts++
	if p.startErr == nil && deliver {
		p.sent++
	}
	return p.startErr
}
func (p *changePorts) Confirm(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	return "nueva@ejemplo.co", p.confirmErr
}
func (p *changePorts) SendEmailChangedNotice(ctx context.Context, to string) error {
	p.notices++
	return nil
}

func (p *changePorts) RevokeAll(ctx context.Context, userID uuid.UUID) error { return nil }
func (p *changePorts) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	p.kept = keepSessionID
	return nil
}

func (p *changePorts) Take(ctx context.Context, keys ...attempts.Key) error {
	for _, k := range keys {
		p.subjects = append(p.subjects, k.Subject)
	}
	return p.takeErr
}
func (p *changePorts) GiveBack(ctx context.Context, keys ...attempts.Key) error { return nil }
func (p *changePorts) Reset(ctx context.Context, key attempts.Key) error        { return nil }

// post envía la petición como userID con role; userID vacío simula que el
// guard no dejó identidad.
func (p *changePorts) post(path, body, userID, role string) (int, string) {
	svc := application.NewUserService(p, fakeHasher{}, noopStarter{}, p, p, p, nil, nil, p, p)
	r := gin.New()
	SetupUserRoutes(r, NewUserHandler(svc), func(roles ...string) gin.HandlerFunc {
		return func(c *gin.Context) {
			if userID != "" {
				c.Set(httpx.CtxUserID, userID)
				c.Set(httpx.CtxUserRole, role)
				c.Set(httpx.CtxSessionID, testSessionID)
			}
		}
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func (p *changePorts) postSelf(path, body string) (int, string) {
	return p.post(path, body, fixedUser.ID.String(), domain.RoleUser)
}

func TestRequestEmailChange_FreeAndTaken_SameResponse(t *testing.T) {
	free, taken := &changePorts{}, &changePorts{}
	taken.exists = true

	freeCode, freeBody := free.postSelf(changePath, changeBody)
	takenCode, takenBody := taken.postSelf(changePath, changeBody)

	if freeCode != 202 || !strings.Contains(freeBody, emailChangeAcceptedMessage) {
		t.Fatalf("expected 202 with the generic message, got %d: %s", freeCode, freeBody)
	}
	if takenCode != freeCode || takenBody != freeBody {
		t.Fatalf("responses differ: %d %s vs %d %s", freeCode, freeBody, takenCode, takenBody)
	}
	if free.sent != 1 || taken.sent != 0 || taken.starts != 1 {
		t.Fatalf("expected a code for both and an email only for the free one, got %+v / %+v", free, taken)
	}
	if strings.Contains(freeBody, "nueva@ejemplo.co") {
		t.Fatalf("response leaked the pending email: %s", freeBody)
	}
}

func TestConfirmEmailChange_Success_IgnoresEmailInBody(t *testing.T) {
	p := &changePorts{}
	code, body := p.postSelf(changePath+"/confirm", `{"code":"123456","new_email":"intruso@ejemplo.co"}`)
	if code != 200 || !strings.Contains(body, emailChangeConfirmedMessage) {
		t.Fatalf("expected 200, got %d: %s", code, body)
	}
	if p.savedEmail != "nueva@ejemplo.co" || p.notices != 1 {
		t.Fatalf("expected the email stored with the code and one notice, got %q, %d", p.savedEmail, p.notices)
	}
	if p.kept.String() != testSessionID {
		t.Fatalf("expected the session of the request to be kept, got %v", p.kept)
	}
}

// Un código inválido y un correo ocupado después de pedir el cambio
// responden lo mismo byte a byte (C6).
func TestConfirmEmailChange_AllCodeFailuresHaveTheSameBody(t *testing.T) {
	invalid := &changePorts{confirmErr: domain.ErrInvalidEmailCode}
	taken := &changePorts{changeErr: domain.ErrEmailTaken}

	code, body := invalid.postSelf(changePath+"/confirm", confirmBody)
	if code != 400 || !strings.Contains(body, `"code":"invalid_code"`) {
		t.Fatalf("expected 400 invalid_code, got %d: %s", code, body)
	}
	takenCode, takenBody := taken.postSelf(changePath+"/confirm", confirmBody)
	if takenCode != code || takenBody != body {
		t.Fatalf("responses differ: %s vs %s", body, takenBody)
	}
	if invalid.notices != 0 || taken.notices != 0 {
		t.Fatal("no notice expected without a change")
	}
}

func TestEmailChange_ErrorResponses(t *testing.T) {
	self, other := fixedUser.ID.String(), uuid.NewString()
	cases := []struct {
		name         string
		ports        *changePorts
		path, body   string
		userID, role string
		status       int
		contains     string
	}{
		{"sin identidad", &changePorts{}, changePath, changeBody, "", "", 401, `"unauthorized"`},
		{"sin identidad al confirmar", &changePorts{}, changePath + "/confirm", confirmBody, "", "", 401, `"unauthorized"`},
		{"ID mal formado", &changePorts{}, "/api/v1/users/abc/email-change", changeBody, self, "user", 400, `"bad_request"`},
		{"otro usuario", &changePorts{}, changePath, changeBody, other, "user", 404, `"not_found"`},
		{"admin sobre otro usuario", &changePorts{}, changePath, changeBody, other, "admin", 404, `"not_found"`},
		{"admin confirma por otro", &changePorts{}, changePath + "/confirm", confirmBody, other, "admin", 404, `"not_found"`},
		{"usuario inactivo", &changePorts{inactive: true}, changePath, changeBody, self, "user", 404, `"not_found"`},
		{"contraseña incorrecta", &changePorts{}, changePath, `{"new_email":"nueva@ejemplo.co","current_password":"otra"}`, self, "user", 403, `"invalid_password"`},
		// httpx.BindJSON nombra los campos ausentes sin guion bajo.
		{"falta la contraseña", &changePorts{}, changePath, `{"new_email":"nueva@ejemplo.co"}`, self, "user", 422, `"currentpassword"`},
		{"falta el correo", &changePorts{}, changePath, `{"current_password":"rio-cometa-azul"}`, self, "user", 422, `"newemail"`},
		{"falta el código", &changePorts{}, changePath + "/confirm", `{}`, self, "user", 422, `"code"`},
		{"correo inválido", &changePorts{}, changePath, `{"new_email":"nueva","current_password":"rio-cometa-azul"}`, self, "user", 422, `"new_email"`},
		{"correo igual al actual", &changePorts{}, changePath, `{"new_email":"A@B.com","current_password":"rio-cometa-azul"}`, self, "user", 422, "ese ya es tu correo"},
		{"antes de 60 segundos", &changePorts{startErr: domain.ErrEmailChangeTooSoon}, changePath, changeBody, self, "user", 429, "Espera un minuto"},
		{"tope de intentos", &changePorts{takeErr: &attempts.LimitError{RetryAfter: time.Minute}}, changePath, changeBody, self, "user", 429, `"rate_limited"`},
		{"tope de intentos al confirmar", &changePorts{takeErr: &attempts.LimitError{RetryAfter: time.Minute}}, changePath + "/confirm", confirmBody, self, "user", 429, `"rate_limited"`},
		{"error interno", &changePorts{startErr: errors.New("detalle privado")}, changePath, changeBody, self, "user", 500, `"internal_error"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := tc.ports.post(tc.path, tc.body, tc.userID, tc.role)
			if status != tc.status || !strings.Contains(body, tc.contains) {
				t.Fatalf("expected %d with %s, got %d: %s", tc.status, tc.contains, status, body)
			}
			if strings.Contains(body, "detalle privado") || strings.Contains(body, changeCurrent) {
				t.Fatalf("response leaked private data: %s", body)
			}
			if tc.ports.sent != 0 || tc.ports.savedEmail != "" {
				t.Fatalf("nothing must be sent or saved, got %+v", tc.ports)
			}
		})
	}
}

// Las dos rutas cuentan con la IP de la conexión (httptest usa 192.0.2.1).
func TestEmailChange_PassesTheClientIP(t *testing.T) {
	for path, body := range map[string]string{changePath: changeBody, changePath + "/confirm": confirmBody} {
		p := &changePorts{}
		p.postSelf(path, body)
		if !slices.Contains(p.subjects, "192.0.2.1") {
			t.Errorf("%s: expected the client IP among the counted subjects, got %v", path, p.subjects)
		}
	}
}
