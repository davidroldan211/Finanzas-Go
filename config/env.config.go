package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Database     DatabaseConfig
	Server       ServerConfig
	App          AppConfig
	SMTP         SMTPConfig
	Verification VerificationConfig
	RateLimit    RateLimitConfig
	Docs         DocsConfig

	// invalidDocsFlag recuerda que API_DOCS traía un valor no admitido, para
	// que lo rechace validateRequired y no la lectura.
	invalidDocsFlag bool
}

type DatabaseConfig struct {
	Host     string `validate:"required"`
	Port     int    `validate:"required"`
	User     string `validate:"required"`
	Password string `validate:"required"`
	Name     string `validate:"required"`
	SSLMode  string `validate:"required"`
}

type ServerConfig struct {
	Host string `validate:"required"`
	Port int    `validate:"required"`
	// TrustedProxies son los proxies de los que se acepta X-Forwarded-For.
	// Vacía: la IP del cliente es la de la conexión.
	TrustedProxies []string
}

type AppConfig struct {
	Environment string `validate:"required"`
}

// SMTPConfig es la conexión al servidor de correo (SPEC 02). En local apunta
// a Mailpit; el proveedor de producción se elige antes de F6.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string // vacío = sin autenticación (Mailpit)
	Password string
	From     string
	// RequireTLS exige STARTTLS. Es true en todo entorno salvo development.
	RequireTLS bool
}

// VerificationConfig guarda la clave con la que se hashean los códigos de
// verificación. Es un secreto de la plataforma: no tiene valor por defecto.
type VerificationConfig struct {
	CodeKey string
}

// RateLimitConfig guarda la clave con la que se ocultan los correos y las
// IPs en los contadores de intentos (SPEC 05). Es un secreto de la
// plataforma: no tiene valor por defecto.
type RateLimitConfig struct {
	Key string
}

// DocsConfig decide si se publica el catálogo de la API en /docs (SPEC 08).
// Está apagado por defecto y no se puede encender en producción.
type DocsConfig struct {
	Enabled bool // API_DOCS
}

// MinRateLimitKeyBytes es el largo mínimo de RATE_LIMIT_KEY.
const MinRateLimitKeyBytes = 32

// noTrustedProxies es el valor de TRUSTED_PROXIES que declara que la API
// recibe el tráfico directo, sin proxy.
const noTrustedProxies = "none"

// MinVerificationCodeKeyBytes es el largo mínimo de VERIFICATION_CODE_KEY.
const MinVerificationCodeKeyBytes = 32

// Errores de configuración (SPEC 02, SPEC 05 y SPEC 08). El servidor no arranca
// con cualquiera de ellos.
var (
	ErrMissingCodeKey = errors.New("config: falta VERIFICATION_CODE_KEY")
	ErrShortCodeKey   = fmt.Errorf("config: VERIFICATION_CODE_KEY debe tener al menos %d bytes", MinVerificationCodeKeyBytes)
	ErrMissingRateKey = errors.New("config: falta RATE_LIMIT_KEY")
	ErrShortRateKey   = fmt.Errorf("config: RATE_LIMIT_KEY debe tener al menos %d bytes", MinRateLimitKeyBytes)
	// Sin los proxies, todos los usuarios compartirían la IP del proxy y
	// llegarían juntos a los topes por IP.
	ErrMissingProxies = errors.New("config: falta TRUSTED_PROXIES en producción (usa none si no hay proxy)")
	ErrMissingSMTP    = errors.New("config: faltan SMTP_HOST, SMTP_PORT o SMTP_FROM")
	// Los mensajes no repiten el valor recibido.
	ErrDocsInProduction = errors.New("config: API_DOCS no puede ser true con APP_ENV=production (quítala o usa false)")
	ErrInvalidDocsFlag  = errors.New("config: API_DOCS solo admite true o false (corrígela o déjala vacía)")
)

// LoadConfig carga la configuración completa del servidor y falla si falta
// un valor obligatorio.
func LoadConfig() (*Config, error) {
	loadDotEnv()
	return fromEnv()
}

// LoadDatabaseConfig carga solo la conexión a la base. Es lo que usa
// cmd/migrate: migrar no necesita el SMTP ni las claves del servidor, así
// que no los exige.
func LoadDatabaseConfig() DatabaseConfig {
	loadDotEnv()
	return readEnv().Database
}

func loadDotEnv() {
	if err := godotenv.Load(); err != nil {
		log.Fatal("Error loading .env file")
	}
}

// fromEnv arma la configuración desde las variables de entorno ya cargadas
// y valida las obligatorias. Separada de LoadConfig para probarla sin .env.
func fromEnv() (*Config, error) {
	cfg := readEnv()
	if err := cfg.validateRequired(); err != nil {
		return nil, err
	}
	if p := cfg.Server.TrustedProxies; len(p) == 1 && strings.EqualFold(p[0], noTrustedProxies) {
		cfg.Server.TrustedProxies = nil
	}
	return cfg, nil
}

// readEnv lee las variables de entorno sin validar las obligatorias.
func readEnv() *Config {
	docsFlag := os.Getenv("API_DOCS")
	Config := &Config{
		Database: DatabaseConfig{
			Host:     getEnv("DB_HOST", "localhost"),
			Port:     getEnvAsInt("DB_PORT", 5432),
			User:     getEnv("DB_USER", "postgres"),
			Password: getEnv("DB_PASSWORD", "password"),
			Name:     getEnv("DB_NAME", "mydb"),
			SSLMode:  getEnv("DB_SSLMODE", "disable"),
		},
		Server: ServerConfig{
			Host:           getEnv("SERVER_HOST", "localhost"),
			Port:           getEnvAsInt("SERVER_PORT", 8080),
			TrustedProxies: getEnvAsList("TRUSTED_PROXIES"),
		},
		App: AppConfig{
			Environment: getEnv("APP_ENV", "development"),
		},
		SMTP: SMTPConfig{
			Host:     os.Getenv("SMTP_HOST"),
			Port:     getEnvAsInt("SMTP_PORT", 0),
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     os.Getenv("SMTP_FROM"),
		},
		Verification: VerificationConfig{
			CodeKey: os.Getenv("VERIFICATION_CODE_KEY"),
		},
		RateLimit: RateLimitConfig{
			Key: os.Getenv("RATE_LIMIT_KEY"),
		},
		Docs: DocsConfig{
			Enabled: docsFlag == "true",
		},
		invalidDocsFlag: docsFlag != "" && docsFlag != "true" && docsFlag != "false",
	}
	Config.SMTP.RequireTLS = !Config.IsDevelopment()
	return Config
}

// validateRequired revisa los valores que no tienen default seguro y los que
// no se admiten.
func (c *Config) validateRequired() error {
	switch {
	case c.Verification.CodeKey == "":
		return ErrMissingCodeKey
	case len(c.Verification.CodeKey) < MinVerificationCodeKeyBytes:
		return ErrShortCodeKey
	case c.RateLimit.Key == "":
		return ErrMissingRateKey
	case len(c.RateLimit.Key) < MinRateLimitKeyBytes:
		return ErrShortRateKey
	case c.IsProduction() && len(c.Server.TrustedProxies) == 0:
		return ErrMissingProxies
	case c.SMTP.Host == "" || c.SMTP.Port == 0 || c.SMTP.From == "":
		return ErrMissingSMTP
	case c.invalidDocsFlag:
		return ErrInvalidDocsFlag
	case c.IsProduction() && c.Docs.Enabled:
		return ErrDocsInProduction
	}
	return nil
}
func (c *Config) IsDevelopment() bool {
	return c.App.Environment == "development"
}

func (c *Config) IsProduction() bool {
	return c.App.Environment == "production"
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func (c *Config) GetDatabaseURL() string {
	return c.Database.URL()
}

// URL devuelve la cadena de conexión. Incluye la contraseña: no se registra
// en logs.
func (d DatabaseConfig) URL() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		d.Host,
		d.Port,
		d.User,
		d.Password,
		d.Name,
		d.SSLMode,
	)
}

func getEnvAsInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func getEnvAsList(key string) []string {
	value := os.Getenv(key)
	if value == "" {
		return nil
	}

	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
