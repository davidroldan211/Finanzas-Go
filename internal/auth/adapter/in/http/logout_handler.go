package http

import (
	"context"
	nethttp "net/http"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/httpx"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Logout cierra la sesión con la que llega la petición.
func (h *AuthHandler) Logout(c *gin.Context) {
	h.closeSessions(c, h.service.Logout)
}

// LogoutAll cierra todas las sesiones del usuario, incluida la actual.
func (h *AuthHandler) LogoutAll(c *gin.Context) {
	h.closeSessions(c, h.service.LogoutAll)
}

// closeSessions no lee el cuerpo ni la ruta: qué se cierra sale solo de la
// identidad que dejó el guard, así que nadie puede nombrar sesiones ajenas
// (SPEC 04, C2).
func (h *AuthHandler) closeSessions(c *gin.Context, closeFn func(context.Context, domain.Identity) error) {
	actor, ok := identityFrom(c)
	if !ok {
		httpx.Abort(c, httpx.Unauthorized(""))
		return
	}
	if err := closeFn(c.Request.Context(), actor); err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.Status(nethttp.StatusNoContent)
}

// identityFrom lee la identidad que el guard dejó en el contexto. Devuelve
// false si la ruta no pasó por él.
func identityFrom(c *gin.Context) (domain.Identity, bool) {
	userID, userErr := uuid.Parse(c.GetString(httpx.CtxUserID))
	sessionID, sessionErr := uuid.Parse(c.GetString(httpx.CtxSessionID))
	if userErr != nil || sessionErr != nil || userID == uuid.Nil || sessionID == uuid.Nil {
		return domain.Identity{}, false
	}
	return domain.Identity{UserID: userID, SessionID: sessionID, Role: c.GetString(httpx.CtxUserRole)}, true
}
