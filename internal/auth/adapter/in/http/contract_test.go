package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/apidocs/apidocstest"
	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/shared/attempts"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// Va aparte porque gosec toma por credencial un literal asignado a Token.
const issuedValue = "valor-de-prueba"

// contractService devuelve en cada caso de uso el error que pida el caso.
type contractService struct {
	in.AuthService
	err error
}

func (s contractService) Login(context.Context, in.LoginCommand) (in.LoginResult, error) {
	if s.err != nil {
		return in.LoginResult{}, s.err
	}
	return in.LoginResult{Token: issuedValue, UserID: uuid.MustParse("11111111-1111-1111-1111-111111111111")}, nil
}
func (s contractService) Logout(context.Context, domain.Identity) error    { return s.err }
func (s contractService) LogoutAll(context.Context, domain.Identity) error { return s.err }

// Cada código documentado de las rutas de auth, con las rutas, el handler y
// el guard reales (SPEC 08).
func TestContract_Auth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	suite := apidocstest.NewSuite(t, "auth")

	const (
		login     = "/api/v1/login"
		validBody = `{"email":"ana@ejemplo.co","password":"una-clave-de-ejemplo"}`
		session   = "Bearer valido"
	)
	failure := errors.New("falla de infraestructura")

	type contractCase struct {
		name   string
		path   string
		header string
		body   string
		err    error
		status int
		want   string // fragmento que confirma por qué rama respondió
	}
	cases := []contractCase{
		{"login", login, "", validBody, nil, http.StatusOK, `"user_id"`},
		{"login sin JSON", login, "", "{", nil, http.StatusBadRequest, `"bad_request"`},
		{"login con credenciales inválidas", login, "", validBody, domain.ErrInvalidCredentials, http.StatusUnauthorized, "Credenciales inválidas."},
		{"login de usuario inactivo", login, "", validBody, domain.ErrUserInactive, http.StatusUnauthorized, "El usuario está inactivo."},
		{"login sin confirmar el correo", login, "", validBody, domain.ErrEmailNotVerified, http.StatusForbidden, `"email_not_verified"`},
		{"login sin campos", login, "", `{}`, nil, http.StatusUnprocessableEntity, `"fields"`},
		{"login con tope", login, "", validBody, &attempts.LimitError{RetryAfter: time.Minute}, http.StatusTooManyRequests, `"rate_limited"`},
		{"login con falla", login, "", validBody, failure, http.StatusInternalServerError, `"internal_error"`},
	}
	for _, path := range []string{"/api/v1/logout", "/api/v1/logout/all"} {
		cases = append(cases,
			contractCase{"cierre " + path, path, session, "", nil, http.StatusNoContent, ""},
			contractCase{"sin sesión " + path, path, "", "", nil, http.StatusUnauthorized, `"unauthorized"`},
			contractCase{"con falla " + path, path, session, "", failure, http.StatusInternalServerError, `"internal_error"`},
		)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			guard := NewGuard(&stubAuthenticator{role: "user"})
			SetupAuthRoutes(router, NewAuthHandler(contractService{err: tc.err}), guard.Handler)

			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			w := suite.Send(t, router, req)

			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.want)
		})
	}

	suite.CheckComplete(t)
}
