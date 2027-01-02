package http

import (
	"github.com/gin-gonic/gin"
)

// SetupUserRoutes configura las rutas para el módulo de usuarios
func SetupUserRoutes(router *gin.Engine, userHandler *UserHandler, authMiddleware func(...string) gin.HandlerFunc) {
	// Recuperar la contraseña (SPEC 06): públicas, porque quien la olvidó no
	// puede iniciar sesión.
	router.POST("/api/v1/password-reset", userHandler.RequestPasswordReset)
	router.POST("/api/v1/password-reset/confirm", userHandler.ResetPassword)

	// Grupo de rutas para usuarios
	userRoutes := router.Group("/api/v1/users")
	{
		// POST /api/v1/users - Registro público; siempre crea rol user
		userRoutes.POST("", userHandler.CreateUser)

		// GET /api/v1/users - Listar usuarios (solo admin)
		userRoutes.GET("", authMiddleware("admin"), userHandler.ListUsers)

		// GET /api/v1/users/me - El usuario de la sesión
		userRoutes.GET("/me", authMiddleware("user", "admin"), userHandler.GetMe)

		// GET /api/v1/users/:id - El propio usuario o un admin
		userRoutes.GET("/:id", authMiddleware("user", "admin"), userHandler.GetUser)

		// PUT /api/v1/users/:id - El propio usuario o un admin; rol y estado solo admin
		userRoutes.PUT("/:id", authMiddleware("user", "admin"), userHandler.UpdateUser)

		// POST /api/v1/users/:id/email-change - Solo el propio usuario; lo decide application
		userRoutes.POST("/:id/email-change", authMiddleware("user", "admin"), userHandler.RequestEmailChange)

		// POST /api/v1/users/:id/email-change/confirm - Solo el propio usuario
		userRoutes.POST("/:id/email-change/confirm", authMiddleware("user", "admin"), userHandler.ConfirmEmailChange)

		// GET /api/v1/users/:id/preferences - El propio usuario o un admin
		userRoutes.GET("/:id/preferences", authMiddleware("user", "admin"), userHandler.GetPreferences)

		// PUT /api/v1/users/:id/preferences - Solo el propio usuario; lo decide application
		userRoutes.PUT("/:id/preferences", authMiddleware("user", "admin"), userHandler.UpdatePreferences)

		// DELETE /api/v1/users/:id - Eliminar usuario (solo admin)
		userRoutes.DELETE("/:id", authMiddleware("admin"), userHandler.DeleteUser)
	}
}
