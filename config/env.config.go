package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Database     DatabaseConfig
	JWT          JWTConfig
	Server       ServerConfig
	App          AppConfig
	SMTP         SMTPConfig
	Verification VerificationConfig
}

type DatabaseConfig struct {
	Host     string `validate:"required"`
	Port     int    `validate:"required"`
	User     string `validate:"required"`
	Password string `validate:"required"`
	Name     string `validate:"required"`
	SSLMode  string `validate:"required"`
}

type JWTConfig struct {
	Secret  string        `validate:"required"`
	Expires time.Duration `validate:"required"`
}

type ServerConfig struct {
	Host           string `validate:"required"`
	Port           int    `validate:"required"`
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

// MinVerificationCodeKeyBytes es el largo mínimo de VERIFICATION_CODE_KEY.
const MinVerificationCodeKeyBytes = 32

// Errores de configuración obligatoria (SPEC 02). El servidor no arranca
// con cualquiera de ellos.
var (
	ErrMissingCodeKey = errors.New("config: falta VERIFICATION_CODE_KEY")
	ErrShortCodeKey   = fmt.Errorf("config: VERIFICATION_CODE_KEY debe tener al menos %d bytes", MinVerificationCodeKeyBytes)
	ErrMissingSMTP    = errors.New("config: faltan SMTP_HOST, SMTP_PORT o SMTP_FROM")
)

// LoadConfig carga la configuración completa del servidor y falla si falta
// un valor obligatorio.
func LoadConfig() (*Config, error) {
	loadDotEnv()
	return fromEnv()
}

// LoadDatabaseConfig carga solo la conexión a la base. Es lo que usa
// cmd/migrate: migrar no necesita el SMTP ni VERIFICATION_CODE_KEY, así que
// no los exige.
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
	return cfg, nil
}

// readEnv lee las variables de entorno sin validar las obligatorias.
func readEnv() *Config {
	jwtExpiresIn, err := time.ParseDuration(getEnv("JWT_EXPIRES_IN", "24h"))

	if err != nil {
		jwtExpiresIn = 24 * time.Hour // 24h por defecto si no se puede parsear
	}

	Config := &Config{
		Database: DatabaseConfig{
			Host:     getEnv("DB_HOST", "localhost"),
			Port:     getEnvAsInt("DB_PORT", 5432),
			User:     getEnv("DB_USER", "postgres"),
			Password: getEnv("DB_PASSWORD", "password"),
			Name:     getEnv("DB_NAME", "mydb"),
			SSLMode:  getEnv("DB_SSLMODE", "disable"),
		},
		JWT: JWTConfig{
			Secret:  getEnv("JWT_SECRET", "your-secret-key-change-in-production"),
			Expires: jwtExpiresIn,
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
	}
	Config.SMTP.RequireTLS = !Config.IsDevelopment()
	return Config
}

// validateRequired revisa los valores que no tienen default seguro.
func (c *Config) validateRequired() error {
	switch {
	case c.Verification.CodeKey == "":
		return ErrMissingCodeKey
	case len(c.Verification.CodeKey) < MinVerificationCodeKeyBytes:
		return ErrShortCodeKey
	case c.SMTP.Host == "" || c.SMTP.Port == 0 || c.SMTP.From == "":
		return ErrMissingSMTP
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
