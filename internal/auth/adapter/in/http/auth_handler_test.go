package http

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/shared/attempts"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// mockAuthUseCase implementa in.AuthService. Se define una sola vez aquí;
// auth_routes_test.go (mismo paquete tras la mudanza a adapter/in/http) lo
// reutiliza.
type mockAuthUseCase struct {
	in.AuthService // los métodos que una prueba no define entran en pánico
	loginFunc      func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error)
}

func (m *mockAuthUseCase) Login(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
	if m.loginFunc != nil {
		return m.loginFunc(ctx, cmd)
	}
	return in.LoginResult{}, nil
}

func setupRouter(handler *AuthHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", handler.Login)
	return r
}

func TestLoginSuccess(t *testing.T) {
	mockUseCase := &mockAuthUseCase{
		loginFunc: func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
			return in.LoginResult{Token: "mocked_token"}, nil
		},
	}
	h := NewAuthHandler(mockUseCase)
	routes := setupRouter(h)

	body := []byte(`{"email":"test@example.com","password":"password123"}`)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	routes.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "mocked_token")
}

func TestLoginValidationError(t *testing.T) {
	mockUseCase := &mockAuthUseCase{}
	h := NewAuthHandler(mockUseCase)
	routes := setupRouter(h)

	body := []byte(`{"email":"bad-email", "password":""}`)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	routes.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"fields"`)
}

func TestLogin_Unauthorized(t *testing.T) {
	mockUC := &mockAuthUseCase{
		loginFunc: func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
			return in.LoginResult{}, domain.ErrInvalidCredentials
		},
	}
	h := NewAuthHandler(mockUC)
	router := setupRouter(h)

	body := []byte(`{"email":"test@example.com", "password":"wrong"}`)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"unauthorized"`)
}

func TestLogin_GenericError_DoesNotLeakMessage(t *testing.T) {
	mockUC := &mockAuthUseCase{
		loginFunc: func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
			return in.LoginResult{}, errors.New("conexión perdida con postgres en 10.0.0.9")
		},
	}
	h := NewAuthHandler(mockUC)
	router := setupRouter(h)

	body := []byte(`{"email":"test@example.com", "password":"whatever"}`)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "10.0.0.9")
}

// --- SPEC 02 ---

func TestLogin_EmailNotVerified_Returns403(t *testing.T) {
	mockUC := &mockAuthUseCase{
		loginFunc: func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
			return in.LoginResult{}, domain.ErrEmailNotVerified
		},
	}
	router := setupRouter(NewAuthHandler(mockUC))

	body := []byte(`{"email":"test@example.com", "password":"right"}`)
	req, _ := http.NewRequest("POST", "/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"email_not_verified"`)
	assert.NotContains(t, w.Body.String(), "token")
}

// --- SPEC 05 ---

func TestLogin_RateLimited_Returns429WithRetryAfter(t *testing.T) {
	var got in.LoginCommand
	router := setupRouter(NewAuthHandler(&mockAuthUseCase{
		loginFunc: func(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
			got = cmd
			return in.LoginResult{}, &attempts.LimitError{RetryAfter: 12 * time.Minute}
		},
	}))
	req := httptest.NewRequest("POST", "/login", bytes.NewBufferString(`{"email":"test@example.com","password":"x"}`))
	req.RemoteAddr = "203.0.113.7:5555"
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "720", w.Header().Get("Retry-After"))
	assert.Contains(t, w.Body.String(), `"code":"rate_limited"`)
	assert.Equal(t, "203.0.113.7", got.ClientIP)
}

// --- SPEC 09 ---

var loggedID = uuid.MustParse("11111111-1111-1111-1111-111111111111")

func postLogin(result in.LoginResult, err error) *httptest.ResponseRecorder {
	router := setupRouter(NewAuthHandler(&mockAuthUseCase{
		loginFunc: func(context.Context, in.LoginCommand) (in.LoginResult, error) { return result, err },
	}))
	req := httptest.NewRequest("POST", "/login", bytes.NewBufferString(`{"email":"ana@ejemplo.co","password":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestLogin_Success_ReturnsExactlyTokenAndUserID(t *testing.T) {
	w := postLogin(in.LoginResult{Token: "mocked_token", UserID: loggedID}, nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"token":"mocked_token","user_id":"11111111-1111-1111-1111-111111111111"}`, w.Body.String())
}

// El doble devuelve un usuario junto con el error para probar que el handler
// no lo escribe (C2).
func TestLogin_Failures_DoNotContainUserID(t *testing.T) {
	for name, err := range map[string]error{
		"credenciales inválidas": domain.ErrInvalidCredentials,
		"usuario inactivo":       domain.ErrUserInactive,
		"correo sin verificar":   domain.ErrEmailNotVerified,
		"tope de intentos":       &attempts.LimitError{RetryAfter: time.Minute},
		"falla interna":          errors.New("falla de infraestructura"),
	} {
		t.Run(name, func(t *testing.T) {
			w := postLogin(in.LoginResult{Token: "mocked_token", UserID: loggedID}, err)

			assert.NotEqual(t, http.StatusOK, w.Code)
			assert.NotContains(t, w.Body.String(), "user_id")
			assert.NotContains(t, w.Body.String(), loggedID.String())
			assert.NotContains(t, w.Body.String(), "mocked_token")
		})
	}
}

// Un correo desconocido no tiene usuario y una contraseña incorrecta sí: la
// respuesta no puede distinguirlos (C2).
func TestLogin_UnknownEmailAndWrongPassword_SameBody(t *testing.T) {
	unknown := postLogin(in.LoginResult{}, domain.ErrInvalidCredentials)
	wrong := postLogin(in.LoginResult{UserID: loggedID}, domain.ErrInvalidCredentials)

	assert.Equal(t, http.StatusUnauthorized, unknown.Code)
	assert.Equal(t, unknown.Code, wrong.Code)
	assert.Equal(t, unknown.Body.String(), wrong.Body.String())
}

// Los espacios alrededor del correo no cuentan para validar el formato
// (issue #43). Lo demás se rechaza igual que antes.
func TestLogin_EmailSpaces(t *testing.T) {
	for body, want := range map[string]int{
		`{"email":"  Ana@Ejemplo.co ","password":"x"}`: http.StatusOK,
		`{"email":"ana @ejemplo.co","password":"x"}`:   http.StatusUnprocessableEntity,
		`{"email":"   ","password":"x"}`:               http.StatusUnprocessableEntity,
		`{"password":"x"}`:                             http.StatusUnprocessableEntity,
		`{"email":null,"password":"x"}`:                http.StatusUnprocessableEntity,
		`{"email":7,"password":"x"}`:                   http.StatusBadRequest,
	} {
		t.Run(body, func(t *testing.T) {
			var got string
			router := setupRouter(NewAuthHandler(&mockAuthUseCase{
				loginFunc: func(_ context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
					got = cmd.Email
					return in.LoginResult{}, nil
				},
			}))
			req := httptest.NewRequest("POST", "/login", bytes.NewBufferString(body))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			assert.Equal(t, want, w.Code, w.Body.String())
			if want == http.StatusOK {
				assert.Equal(t, "Ana@Ejemplo.co", got)
			} else {
				assert.Empty(t, got, "una petición inválida no llega al servicio")
			}
			if want == http.StatusUnprocessableEntity {
				assert.Contains(t, w.Body.String(), `"fields":{"email"`)
			}
		})
	}
}
