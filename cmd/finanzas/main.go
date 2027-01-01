package main

import (
	"context"
	"finanzas-api/config"
	"finanzas-api/internal/auth"
	attemptspg "finanzas-api/internal/shared/attempts/postgres"
	DataBase "finanzas-api/internal/shared/db"
	"finanzas-api/internal/shared/email"
	"finanzas-api/internal/shared/security"
	"finanzas-api/internal/users"
	"finanzas-api/internal/verification"
	"fmt"
	"log"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func main() {

	var r *gin.Engine
	var db *gorm.DB

	config, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("Error cargando la configuración: %v", err)
	}

	// El modo de Gin se fija ANTES de gin.Default(): si se fija después, el
	// logger/recovery ya se construyeron en modo debug.
	switch config.App.Environment {
	case "development":
		gin.SetMode(gin.DebugMode)
		log.Println("⚙️ Running in development mode")
	case "production":
		gin.SetMode(gin.ReleaseMode)
		log.Println("💯 Running in production mode")
	case "test":
		gin.SetMode(gin.TestMode)
		log.Println("🛠️ Running in test mode")
	default:
		gin.SetMode(gin.DebugMode)
		log.Println("Running in default (development) mode")
	}

	r = gin.Default()

	trustedProxies := []string(nil)
	if config.App.Environment == "production" {
		trustedProxies = config.Server.TrustedProxies
	}
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		log.Fatalf("Error configurando trusted proxies: %v", err)
	}

	db, err = DataBase.NewPostgresDB(config)
	if err != nil {
		panic(fmt.Sprintf("Error connecting to the database: %v", err))

	}

	hasher := security.NewBcryptHasher(bcrypt.DefaultCost)
	// Hash ficticio del login: sale del mismo hasher para compartir su costo.
	dummyHash, err := hasher.Hash(uuid.NewString())
	if err != nil {
		log.Fatalf("Error generando el hash ficticio del login: %v", err)
	}

	codes, err := security.NewHMACCodeGenerator(config.Verification.CodeKey)
	if err != nil {
		log.Fatalf("Error configurando los códigos de verificación: %v", err)
	}
	limiter, err := attemptspg.NewLimiter(db, []byte(config.RateLimit.Key))
	if err != nil {
		log.Fatalf("Error configurando los topes de intentos: %v", err)
	}
	// El envío va en segundo plano: la respuesta HTTP no espera al SMTP (A5).
	mailer := email.NewAsyncSender(email.NewSMTPSender(email.SMTPConfig{
		Host:       config.SMTP.Host,
		Port:       config.SMTP.Port,
		Username:   config.SMTP.Username,
		Password:   config.SMTP.Password,
		From:       config.SMTP.From,
		RequireTLS: config.SMTP.RequireTLS,
	}), email.DefaultAsyncTimeout)

	authModule := auth.NewModule(db, hasher, dummyHash, security.NewSessionTokens(), limiter)

	// users y verification se necesitan mutuamente: el registro (users)
	// inicia la verificación y la confirmación (verification) marca el
	// correo en users (C12: solo users escribe su tabla). El ciclo se rompe
	// con un EmailConfirmer que delega en userModule, asignado justo después.
	var userModule *users.Module
	verifyModule := verification.NewVerificationModule(db, codes, mailer,
		emailConfirmerFunc(func(ctx context.Context, userID uuid.UUID) error {
			return userModule.Service.MarkEmailVerified(ctx, userID)
		}), limiter)
	userModule = users.NewModule(db, hasher, verifyModule.Service,
		hasher, emailChangeAdapter{verification: verifyModule.Service}, mailer,
		passwordResetAdapter{verification: verifyModule.Service}, mailer, authModule.Service, limiter)

	authModule.RegisterRoutes(r)
	userModule.RegisterRoutes(r, authModule.Guard())
	verifyModule.RegisterRoutes(r)

	log.Println("🚀 Servidor iniciado en " + config.Server.Host + ":" + strconv.Itoa(config.Server.Port))
	if err := r.Run(config.Server.Host + ":" + strconv.Itoa(config.Server.Port)); err != nil {
		log.Fatalf("Error iniciando el servidor: %v", err)
	}

}

// emailConfirmerFunc adapta una función al puerto
// verification/port/out.EmailConfirmer.
type emailConfirmerFunc func(ctx context.Context, userID uuid.UUID) error

func (f emailConfirmerFunc) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	return f(ctx, userID)
}
