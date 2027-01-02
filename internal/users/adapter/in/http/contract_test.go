package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/apidocs/apidocstest"
	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// contractService devuelve en cada caso de uso el error que pida el caso.
type contractService struct {
	in.UserService
	err error
}

func contractUser() *domain.User {
	at := time.Date(2026, 1, 15, 10, 30, 0, 0, time.UTC)
	return &domain.User{
		ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Email: "ana@ejemplo.co",
		FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser, IsActive: true,
		CreatedAt: at, UpdatedAt: at,
	}
}

func (s contractService) Create(context.Context, in.CreateUserCommand) error { return s.err }

func (s contractService) GetByID(context.Context, in.Actor, uuid.UUID) (*domain.User, error) {
	return contractUser(), s.err
}

func (s contractService) Update(context.Context, in.Actor, in.UpdateUserCommand) (*domain.User, error) {
	return contractUser(), s.err
}

func (s contractService) Delete(context.Context, uuid.UUID) error { return s.err }

func (s contractService) List(context.Context, in.ListUsersQuery) ([]*domain.User, error) {
	return []*domain.User{contractUser()}, s.err
}

func (s contractService) RequestEmailChange(context.Context, in.Actor, in.RequestEmailChangeCommand) error {
	return s.err
}

func (s contractService) ConfirmEmailChange(context.Context, in.Actor, in.ConfirmEmailChangeCommand) error {
	return s.err
}

func (s contractService) RequestPasswordReset(context.Context, in.RequestPasswordResetCommand) error {
	return s.err
}

func (s contractService) ResetPassword(context.Context, in.ResetPasswordCommand) error {
	return s.err
}

func (s contractService) GetPreferences(context.Context, in.Actor, uuid.UUID) (domain.Preferences, error) {
	return domain.Preferences{MainCurrency: money.COP}, s.err
}

func (s contractService) UpdatePreferences(context.Context, in.Actor, in.UpdatePreferencesCommand) (domain.Preferences, error) {
	return domain.Preferences{MainCurrency: money.USD}, s.err
}

// Sesiones que entiende contractGuard. Sin cabecera no hay sesión.
const (
	contractAsUser  = "Bearer usuario"
	contractAsAdmin = "Bearer administrador"
	contractBroken  = "Bearer falla"
)

// contractGuard responde como el guard real: 401 sin sesión, 500 si no puede
// comprobarla y 403 si el rol no está permitido.
func contractGuard(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var role string
		switch c.GetHeader("Authorization") {
		case contractAsUser:
			role = domain.RoleUser
		case contractAsAdmin:
			role = domain.RoleAdmin
		case contractBroken:
			httpx.Abort(c, httpx.Wrap(errors.New("falla de infraestructura")))
			return
		default:
			httpx.Abort(c, httpx.Unauthorized(""))
			return
		}
		if !slices.Contains(roles, role) {
			httpx.Abort(c, httpx.Forbidden(""))
			return
		}
		c.Set(httpx.CtxUserID, contractUser().ID.String())
		c.Set(httpx.CtxUserRole, role)
		c.Set(httpx.CtxSessionID, testSessionID)
		c.Next()
	}
}

// Cada código documentado de las rutas de users, con las rutas y el handler
// reales (SPEC 08).
func TestContract_Users(t *testing.T) {
	gin.SetMode(gin.TestMode)
	suite := apidocstest.NewSuite(t, "users")

	const (
		users        = "/api/v1/users"
		me           = users + "/me"
		one          = users + "/11111111-1111-1111-1111-111111111111"
		prefs        = one + "/preferences"
		change       = one + "/email-change"
		confirm      = change + "/confirm"
		reset        = "/api/v1/password-reset"
		resetConfirm = reset + "/confirm"

		createBody       = `{"email":"ana@ejemplo.co","first_name":"Ana","last_name":"Pérez","password":"una-clave-de-ejemplo"}`
		updateBody       = `{"first_name":"Ana"}`
		prefsBody        = `{"main_currency":"USD"}`
		changeBody       = `{"new_email":"ana.nueva@ejemplo.co","current_password":"una-clave-de-ejemplo"}`
		codeBody         = `{"code":"123456"}`
		resetBody        = `{"email":"ana@ejemplo.co"}`
		resetConfirmBody = `{"email":"ana@ejemplo.co","code":"123456","new_password":"otra-clave-de-ejemplo"}`
	)
	failure := errors.New("falla de infraestructura")
	limit := &attempts.LimitError{RetryAfter: time.Minute}
	invalid := func(field, msg string) error {
		return &domain.ValidationError{Fields: map[string]string{field: msg}}
	}

	type contractCase struct {
		name    string
		method  string
		path    string
		session string
		body    string
		err     error
		status  int
		want    string // fragmento que confirma por qué rama respondió
	}
	cases := []contractCase{
		{"registro", "POST", users, "", createBody, nil, 202, registrationAcceptedMessage},
		{"registro sin JSON", "POST", users, "", "{", nil, 400, "no es JSON válido"},
		{"registro sin campos", "POST", users, "", `{}`, nil, 422, "'required'"},
		{"registro con datos inválidos", "POST", users, "", createBody, invalid("email", "formato de email inválido"), 422, "formato de email"},
		{"registro con tope", "POST", users, "", createBody, limit, 429, `"rate_limited"`},
		{"registro con falla", "POST", users, "", createBody, failure, 500, `"internal_error"`},

		{"listado", "GET", users + "?limit=5&offset=0", contractAsAdmin, "", nil, 200, `"pagination"`},
		{"listado sobre el máximo", "GET", users + "?limit=500", contractAsAdmin, "", nil, 200, `"limit":500`},
		{"listado sin sesión", "GET", users, "", "", nil, 401, `"unauthorized"`},
		{"listado sin ser admin", "GET", users, contractAsUser, "", nil, 403, `"forbidden"`},
		{"listado negativo", "GET", users + "?limit=-1", contractAsAdmin, "", invalid("pagination", "limit y offset deben ser no negativos"), 422, `"pagination"`},
		{"listado con falla", "GET", users, contractAsAdmin, "", failure, 500, `"internal_error"`},

		{"perfil propio", "GET", me, contractAsUser, "", nil, 200, `"full_name"`},
		{"perfil propio sin usuario", "GET", me, contractAsUser, "", domain.ErrUserNotFound, 404, "Usuario no encontrado."},

		{"consulta", "GET", one, contractAsUser, "", nil, 200, `"full_name"`},
		{"consulta con id mal formado", "GET", users + "/abc", contractAsUser, "", nil, 400, "ID de usuario inválido."},
		{"consulta con id nulo", "GET", users + "/" + uuid.Nil.String(), contractAsAdmin, "", domain.ErrInvalidUserID, 400, "ID de usuario inválido."},
		{"consulta sin usuario", "GET", one, contractAsUser, "", domain.ErrUserNotFound, 404, "Usuario no encontrado."},

		{"actualización", "PUT", one, contractAsUser, updateBody, nil, 200, `"user"`},
		{"actualización con id mal formado", "PUT", users + "/abc", contractAsUser, updateBody, nil, 400, "ID de usuario inválido."},
		{"actualización sin JSON", "PUT", one, contractAsUser, "{", nil, 400, "no es JSON válido"},
		{"actualización de rol sin ser admin", "PUT", one, contractAsUser, `{"role":"admin"}`, domain.ErrForbidden, 403, "Solo un administrador"},
		{"actualización sin usuario", "PUT", one, contractAsUser, updateBody, domain.ErrUserNotFound, 404, "Usuario no encontrado."},
		{"actualización del correo", "PUT", one, contractAsUser, `{"email":"ana.nueva@ejemplo.co"}`, nil, 422, "email-change"},
		{"actualización con rol inexistente", "PUT", one, contractAsAdmin, `{"role":"otro"}`, nil, 422, "'oneof'"},
		{"actualización sin nombre", "PUT", one, contractAsUser, `{"first_name":""}`, invalid("first_name", "el nombre es obligatorio"), 422, `"first_name"`},

		{"eliminación", "DELETE", one, contractAsAdmin, "", nil, 200, `"message"`},
		{"eliminación con id mal formado", "DELETE", users + "/abc", contractAsAdmin, "", nil, 400, "ID de usuario inválido."},
		{"eliminación sin ser admin", "DELETE", one, contractAsUser, "", nil, 403, `"forbidden"`},
		{"eliminación sin usuario", "DELETE", one, contractAsAdmin, "", domain.ErrUserNotFound, 404, "Usuario no encontrado."},

		{"preferencias", "GET", prefs, contractAsUser, "", nil, 200, `"main_currency":"COP"`},
		{"preferencias con id mal formado", "GET", users + "/abc/preferences", contractAsUser, "", nil, 400, "ID de usuario inválido."},
		{"preferencias sin usuario", "GET", prefs, contractAsUser, "", domain.ErrUserNotFound, 404, "Usuario no encontrado."},

		{"cambio de preferencias", "PUT", prefs, contractAsUser, prefsBody, nil, 200, `"main_currency":"USD"`},
		{"cambio de preferencias con id mal formado", "PUT", users + "/abc/preferences", contractAsUser, prefsBody, nil, 400, "ID de usuario inválido."},
		{"cambio de preferencias sin JSON", "PUT", prefs, contractAsUser, "{", nil, 400, "no es JSON válido"},
		{"cambio de preferencias ajenas", "PUT", prefs, contractAsAdmin, prefsBody, domain.ErrNotOwner, 403, "sus preferencias"},
		{"cambio de preferencias sin usuario", "PUT", prefs, contractAsUser, prefsBody, domain.ErrUserNotFound, 404, "Usuario no encontrado."},
		{"cambio de preferencias sin moneda", "PUT", prefs, contractAsUser, `{}`, invalid("main_currency", "la moneda principal es obligatoria"), 422, "obligatoria"},
		{"cambio a una moneda no admitida", "PUT", prefs, contractAsUser, `{"main_currency":"ABC"}`, invalid("main_currency", "moneda no admitida; usa COP, USD o EUR"), 422, "no admitida"},

		{"cambio de correo", "POST", change, contractAsUser, changeBody, nil, 202, emailChangeAcceptedMessage},
		{"cambio de correo con id mal formado", "POST", users + "/abc/email-change", contractAsUser, changeBody, nil, 400, "ID de usuario inválido."},
		{"cambio de correo sin JSON", "POST", change, contractAsUser, "{", nil, 400, "no es JSON válido"},
		{"cambio de correo con contraseña incorrecta", "POST", change, contractAsUser, changeBody, domain.ErrInvalidPassword, 403, `"invalid_password"`},
		{"cambio de correo sin usuario", "POST", change, contractAsUser, changeBody, domain.ErrUserNotFound, 404, "Usuario no encontrado."},
		{"cambio de correo sin campos", "POST", change, contractAsUser, `{}`, nil, 422, "'required'"},
		{"cambio a un correo mal escrito", "POST", change, contractAsUser, changeBody, invalid("new_email", "formato de email inválido"), 422, "formato de email"},
		{"cambio al mismo correo", "POST", change, contractAsUser, changeBody, invalid("new_email", "ese ya es tu correo"), 422, "ya es tu correo"},
		{"cambio de correo con tope", "POST", change, contractAsUser, changeBody, limit, 429, "Demasiados intentos."},
		{"cambio de correo muy pronto", "POST", change, contractAsUser, changeBody, domain.ErrEmailChangeTooSoon, 429, "Espera un minuto"},

		{"confirmación de correo", "POST", confirm, contractAsUser, codeBody, nil, 200, emailChangeConfirmedMessage},
		{"confirmación con id mal formado", "POST", users + "/abc/email-change/confirm", contractAsUser, codeBody, nil, 400, "ID de usuario inválido."},
		{"confirmación sin JSON", "POST", confirm, contractAsUser, "{", nil, 400, "no es JSON válido"},
		{"confirmación con código que no sirve", "POST", confirm, contractAsUser, codeBody, domain.ErrInvalidEmailCode, 400, `"invalid_code"`},
		{"confirmación sin usuario", "POST", confirm, contractAsUser, codeBody, domain.ErrUserNotFound, 404, "Usuario no encontrado."},
		{"confirmación sin código", "POST", confirm, contractAsUser, `{}`, nil, 422, "'required'"},
		{"confirmación con tope", "POST", confirm, contractAsUser, codeBody, limit, 429, `"rate_limited"`},

		{"pedido de código", "POST", reset, "", resetBody, nil, 202, resetAcceptedMessage},
		{"pedido de código sin JSON", "POST", reset, "", "{", nil, 400, "no es JSON válido"},
		{"pedido de código sin correo", "POST", reset, "", `{}`, nil, 422, "'required'"},
		{"pedido de código con correo mal escrito", "POST", reset, "", resetBody, invalid("email", "formato de email inválido"), 422, "formato de email"},
		{"pedido de código con tope", "POST", reset, "", resetBody, limit, 429, `"rate_limited"`},
		{"pedido de código con falla", "POST", reset, "", resetBody, failure, 500, `"internal_error"`},

		{"contraseña nueva", "POST", resetConfirm, "", resetConfirmBody, nil, 200, resetDoneMessage},
		{"contraseña nueva sin JSON", "POST", resetConfirm, "", "{", nil, 400, "no es JSON válido"},
		{"contraseña nueva con código que no sirve", "POST", resetConfirm, "", resetConfirmBody, domain.ErrInvalidResetCode, 400, `"invalid_code"`},
		{"contraseña nueva sin campos", "POST", resetConfirm, "", `{}`, nil, 422, "'required'"},
		{"contraseña nueva que no cumple", "POST", resetConfirm, "", resetConfirmBody, invalid("new_password", "la contraseña debe tener al menos 12 caracteres"), 422, "12 caracteres"},
		{"contraseña nueva con tope", "POST", resetConfirm, "", resetConfirmBody, limit, 429, `"rate_limited"`},
		{"contraseña nueva con falla", "POST", resetConfirm, "", resetConfirmBody, failure, 500, `"internal_error"`},
	}

	// Toda ruta con sesión responde 401 sin ella, y 500 si falla al
	// comprobarla o en el caso de uso.
	guarded := []struct{ method, path, body string }{
		{"GET", me, ""},
		{"GET", one, ""},
		{"PUT", one, updateBody},
		{"DELETE", one, ""},
		{"GET", prefs, ""},
		{"PUT", prefs, prefsBody},
		{"POST", change, changeBody},
		{"POST", confirm, codeBody},
	}
	for _, r := range guarded {
		route := r.method + " " + r.path
		cases = append(cases,
			contractCase{"sin sesión " + route, r.method, r.path, "", r.body, nil, 401, `"unauthorized"`},
			contractCase{"falla del guard " + route, r.method, r.path, contractBroken, r.body, nil, 500, `"internal_error"`},
			contractCase{"falla del caso de uso " + route, r.method, r.path, contractAsAdmin, r.body, failure, 500, `"internal_error"`},
		)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			SetupUserRoutes(router, NewUserHandler(contractService{err: tc.err}), contractGuard)

			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.session != "" {
				req.Header.Set("Authorization", tc.session)
			}
			w := suite.Send(t, router, req)

			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.want)
			// Solo los topes de intentos dicen cuánto esperar.
			if tc.status == http.StatusTooManyRequests {
				assert.Equal(t, errors.Is(tc.err, limit), w.Header().Get("Retry-After") != "")
			}
		})
	}

	suite.CheckComplete(t)
}
