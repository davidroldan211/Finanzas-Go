package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// stubLogout registra qué caso de uso se llamó y con qué identidad.
type stubLogout struct {
	in.AuthService
	calls []string
	actor domain.Identity
	err   error
}

func (s *stubLogout) Logout(ctx context.Context, actor domain.Identity) error {
	s.calls, s.actor = append(s.calls, "one"), actor
	return s.err
}
func (s *stubLogout) LogoutAll(ctx context.Context, actor domain.Identity) error {
	s.calls, s.actor = append(s.calls, "all"), actor
	return s.err
}

var logoutPaths = map[string]string{"/api/v1/logout": "one", "/api/v1/logout/all": "all"}

// postLogout pasa por las rutas y el guard reales.
func postLogout(svc *stubLogout, path, header, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	SetupAuthRoutes(r, NewAuthHandler(svc), NewGuard(&stubAuthenticator{role: "user"}).Handler)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	r.ServeHTTP(w, req)
	return w
}

func TestLogout_Returns204AndUsesOnlyTheGuardIdentity(t *testing.T) {
	// El cuerpo nombra a otro usuario y otra sesión: se ignora (C2).
	const body = `{"user_id":"99999999-9999-9999-9999-999999999999","session_id":"99999999-9999-9999-9999-999999999999"}`
	want := guardIdentity
	want.Role = "user"

	for path, call := range logoutPaths {
		svc := &stubLogout{}
		w := postLogout(svc, path, "Bearer valido", body)

		assert.Equal(t, http.StatusNoContent, w.Code, path)
		assert.Empty(t, w.Body.String(), path)
		assert.Equal(t, []string{call}, svc.calls, path)
		assert.Equal(t, want, svc.actor, path)
	}
}

func TestLogout_WithoutValidSession_Returns401(t *testing.T) {
	for path := range logoutPaths {
		for _, header := range []string{"", "Bearer cerrado"} {
			svc := &stubLogout{}
			w := postLogout(svc, path, header, "")
			assert.Equal(t, http.StatusUnauthorized, w.Code, path)
			assert.Empty(t, svc.calls, path)
		}
	}
}

// Una ruta mal registrada, sin guard, no cierra nada.
func TestLogout_WithoutGuard_Returns401(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &stubLogout{}
	r := gin.New()
	r.POST("/logout", NewAuthHandler(svc).Logout)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/logout", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, svc.calls)
}

// Si no se pudo cerrar, el cliente debe saberlo: nunca un 204 falso.
func TestLogout_ServiceError_Returns500WithoutDetails(t *testing.T) {
	for path := range logoutPaths {
		w := postLogout(&stubLogout{err: errors.New("postgres caído en 10.0.0.9")}, path, "Bearer valido", "")
		assert.Equal(t, http.StatusInternalServerError, w.Code, path)
		assert.NotContains(t, w.Body.String(), "10.0.0.9", path)
	}
}
