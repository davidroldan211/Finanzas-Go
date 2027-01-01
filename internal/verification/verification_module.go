package verification

import (
	verificationhttp "finanzas-api/internal/verification/adapter/in/http"
	"finanzas-api/internal/verification/adapter/out/postgres"
	"finanzas-api/internal/verification/application"
	"finanzas-api/internal/verification/port/in"
	"finanzas-api/internal/verification/port/out"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Module es el composition root del módulo verification.
type Module struct {
	Service in.VerificationService
	Handler *verificationhttp.VerificationHandler
}

// NewVerificationModule construye el módulo. Los adaptadores de Postgres
// (códigos y proyección read-only de users) se arman aquí; codes, sender y
// confirmer los construye main: el generador guarda la clave, el sender la
// configuración SMTP, confirmer delega en el módulo users y limiter aplica
// los topes de intentos (SPEC 05).
func NewVerificationModule(db *gorm.DB, codes out.CodeGenerator, sender out.EmailSender, confirmer out.EmailConfirmer, limiter out.AttemptLimiter) *Module {
	repo := postgres.NewVerificationPostgresRepository(db)
	users := postgres.NewUserLookup(db)
	svc := application.NewVerificationService(repo, users, codes, sender, confirmer, limiter)
	handler := verificationhttp.NewVerificationHandler(svc)

	return &Module{
		Service: svc,
		Handler: handler,
	}
}

// RegisterRoutes registra las rutas del módulo verification.
func (m *Module) RegisterRoutes(router *gin.Engine) {
	verificationhttp.SetupVerificationRoutes(router, m.Handler)
}
