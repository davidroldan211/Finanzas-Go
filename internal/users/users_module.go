package users

import (
	"finanzas-api/internal/httpx"
	userhttp "finanzas-api/internal/users/adapter/in/http"
	"finanzas-api/internal/users/adapter/out/postgres"
	"finanzas-api/internal/users/application"
	"finanzas-api/internal/users/port/in"
	"finanzas-api/internal/users/port/out"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Module es el composition root del módulo users: arma el adaptador de
// salida, la aplicación y el adaptador de entrada.
type Module struct {
	Service in.UserService
	Handler *userhttp.UserHandler
}

// NewModule construye el módulo. main conecta los puertos de salida:
//   - hasher y passwords los satisface el mismo *security.BcryptHasher;
//   - starter es el servicio de verification, que inicia la verificación
//     del correo de un usuario nuevo;
//   - emailCodes es el adaptador de main sobre verification y notifier el
//     envío de correo, ambos para el cambio de correo (SPEC 03);
//   - resetCodes es el adaptador de main sobre verification y resetNotifier
//     el envío de correo, ambos para recuperar la contraseña (SPEC 06);
//   - sessions es el servicio de auth, que cierra sesiones (SPEC 04);
//   - limiter aplica los topes de intentos (SPEC 05).
func NewModule(
	db *gorm.DB,
	hasher out.PasswordHasher,
	starter out.EmailVerificationStarter,
	passwords out.PasswordVerifier,
	emailCodes out.EmailChangeVerifier,
	notifier out.EmailChangeNotifier,
	resetCodes out.PasswordResetVerifier,
	resetNotifier out.PasswordChangeNotifier,
	sessions out.SessionRevoker,
	limiter out.AttemptLimiter,
) *Module {
	repo := postgres.NewUserPostgresRepository(db)
	svc := application.NewUserService(repo, hasher, starter, passwords, emailCodes, notifier, resetCodes, resetNotifier, sessions, limiter)
	handler := userhttp.NewUserHandler(svc)

	return &Module{
		Service: svc,
		Handler: handler,
	}
}

// RegisterRoutes registra las rutas del módulo users.
func (m *Module) RegisterRoutes(router *gin.Engine, authGuard httpx.AuthGuard) {
	userhttp.SetupUserRoutes(router, m.Handler, authGuard)
}
