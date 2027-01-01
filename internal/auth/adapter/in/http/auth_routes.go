package http

import (
	"finanzas-api/internal/httpx"

	"github.com/gin-gonic/gin"
)

// SetupAuthRoutes registra las rutas de auth. guard() sin roles acepta a
// cualquier usuario autenticado.
func SetupAuthRoutes(router *gin.Engine, h *AuthHandler, guard httpx.AuthGuard) {
	router.POST("/api/v1/login", h.Login)

	// Cierran solo sesiones propias y responden 204 sin cuerpo.
	router.POST("/api/v1/logout", guard(), h.Logout)
	router.POST("/api/v1/logout/all", guard(), h.LogoutAll)
}
