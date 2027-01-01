package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/httpx"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// stubAuthenticator acepta solo el token "valido"; cualquier otro da
// ErrInvalidToken. Con err definido, toda validación falla con ese error.
type stubAuthenticator struct {
	role string
	err  error
	got  []string
}

var guardIdentity = domain.Identity{
	UserID:    uuid.MustParse("12345678-1234-1234-1234-123456789012"),
	SessionID: uuid.MustParse("87654321-4321-4321-4321-210987654321"),
}

func (s *stubAuthenticator) Authenticate(ctx context.Context, token string) (domain.Identity, error) {
	s.got = append(s.got, token)
	if s.err != nil {
		return domain.Identity{}, s.err
	}
	if token != "valido" {
		return domain.Identity{}, domain.ErrInvalidToken
	}
	id := guardIdentity
	id.Role = s.role
	return id, nil
}

// request pasa por el guard hacia un handler que devuelve lo que quedó en
// el contexto. reached indica si el handler llegó a ejecutarse.
func request(auth *stubAuthenticator, header string, roles ...string) (w *httptest.ResponseRecorder, reached bool) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/protected", NewGuard(auth).Handler(roles...), func(c *gin.Context) {
		reached = true
		c.JSON(http.StatusOK, gin.H{
			"user": c.GetString(httpx.CtxUserID), "role": c.GetString(httpx.CtxUserRole), "session": c.GetString(httpx.CtxSessionID),
		})
	})
	w = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/protected", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	r.ServeHTTP(w, req)
	return w, reached
}

func TestGuard_Success_LeavesIdentityInContext(t *testing.T) {
	for _, header := range []string{"Bearer valido", "  Bearer    valido   ", "bearer valido", "valido"} {
		auth := &stubAuthenticator{role: "admin"}
		w, _ := request(auth, header, "admin")

		assert.Equal(t, http.StatusOK, w.Code, header)
		assert.Equal(t, []string{"valido"}, auth.got, header)
		assert.JSONEq(t, `{"user":"12345678-1234-1234-1234-123456789012","role":"admin","session":"87654321-4321-4321-4321-210987654321"}`, w.Body.String())
	}
}

func TestGuard_WithoutRoles_AcceptsAnyAuthenticatedUser(t *testing.T) {
	w, reached := request(&stubAuthenticator{role: "user"}, "Bearer valido")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, reached)
}

func TestGuard_WrongRole_Returns403(t *testing.T) {
	w, reached := request(&stubAuthenticator{role: "user"}, "Bearer valido", "admin")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"forbidden"`)
	assert.False(t, reached)
}

// Sin cabecera, sin token, o con uno que no sirve por cualquier razón, el
// 401 es idéntico byte a byte (C9).
func TestGuard_EveryUnauthorizedHasTheSameBody(t *testing.T) {
	want, _ := request(&stubAuthenticator{role: "admin"}, "", "admin")
	assert.Equal(t, http.StatusUnauthorized, want.Code)
	assert.Contains(t, want.Body.String(), `"code":"unauthorized"`)

	for _, header := range []string{"Bearer", "Bearer desconocido", "sin-prefijo"} {
		w, reached := request(&stubAuthenticator{role: "admin"}, header, "admin")
		assert.Equal(t, want.Code, w.Code, header)
		assert.Equal(t, want.Body.String(), w.Body.String(), header)
		assert.Equal(t, want.Header(), w.Header(), header)
		assert.False(t, reached, header)
	}
}

// Si la base falla, el guard no deja pasar y no lo disfraza de 401 (C8).
func TestGuard_InfraError_FailsClosedWith500(t *testing.T) {
	w, reached := request(&stubAuthenticator{err: errors.New("postgres caído en 10.0.0.9")}, "Bearer valido", "admin")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "10.0.0.9")
	assert.False(t, reached)
}
