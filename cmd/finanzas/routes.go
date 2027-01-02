package main

import (
	"context"

	"finanzas-api/internal/auth"
	attemptspg "finanzas-api/internal/shared/attempts/postgres"
	"finanzas-api/internal/shared/email"
	"finanzas-api/internal/shared/security"
	"finanzas-api/internal/users"
	"finanzas-api/internal/verification"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// routeDeps es lo que main construye y los módulos necesitan.
type routeDeps struct {
	db            *gorm.DB
	hasher        *security.BcryptHasher
	dummyHash     string
	sessionTokens *security.SessionTokens
	codes         *security.HMACCodeGenerator
	mailer        *email.AsyncSender
	limiter       *attemptspg.Limiter
}

// registerRoutes construye los módulos y registra sus rutas en r. Aquí se
// registra todo módulo nuevo: la prueba de rutas usa esta misma función.
func registerRoutes(r *gin.Engine, deps routeDeps) {
	authModule := auth.NewModule(deps.db, deps.hasher, deps.dummyHash, deps.sessionTokens, deps.limiter)

	// users y verification se necesitan mutuamente: el registro (users)
	// inicia la verificación y la confirmación (verification) marca el
	// correo en users (C12: solo users escribe su tabla). El ciclo se rompe
	// con un EmailConfirmer que delega en userModule, asignado justo después.
	var userModule *users.Module
	verifyModule := verification.NewVerificationModule(deps.db, deps.codes, deps.mailer,
		emailConfirmerFunc(func(ctx context.Context, userID uuid.UUID) error {
			return userModule.Service.MarkEmailVerified(ctx, userID)
		}), deps.limiter)
	userModule = users.NewModule(deps.db, deps.hasher, verifyModule.Service,
		deps.hasher, emailChangeAdapter{verification: verifyModule.Service}, deps.mailer,
		passwordResetAdapter{verification: verifyModule.Service}, deps.mailer, authModule.Service, deps.limiter)

	authModule.RegisterRoutes(r)
	userModule.RegisterRoutes(r, authModule.Guard())
	verifyModule.RegisterRoutes(r)
}

// emailConfirmerFunc adapta una función al puerto
// verification/port/out.EmailConfirmer.
type emailConfirmerFunc func(ctx context.Context, userID uuid.UUID) error

func (f emailConfirmerFunc) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	return f(ctx, userID)
}
