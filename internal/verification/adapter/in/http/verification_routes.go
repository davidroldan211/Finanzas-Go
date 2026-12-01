package http

import (
	"github.com/gin-gonic/gin"
)

// SetupVerificationRoutes registra las rutas públicas de verificación de
// correo. Son públicas a propósito: quien las usa todavía no puede iniciar
// sesión. Ninguna respuesta revela si un correo existe (SPEC 02).
func SetupVerificationRoutes(router *gin.Engine, verificationHandler *VerificationHandler) {
	verificationRoutes := router.Group("/api/v1/verification")
	{
		// POST /api/v1/verification/confirm - {email, code}: 200 o 400 invalid_code
		verificationRoutes.POST("/confirm", verificationHandler.Confirm)
		// POST /api/v1/verification/resend - {email}: siempre 202
		verificationRoutes.POST("/resend", verificationHandler.Resend)
	}
}
