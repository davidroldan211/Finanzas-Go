package config

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

// setValidEnv deja un entorno mínimo válido. Las claves se arman en tiempo
// de ejecución: ninguna es un secreto real.
func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("SMTP_HOST", "localhost")
	t.Setenv("SMTP_PORT", "1025")
	t.Setenv("SMTP_FROM", "no-responder@ejemplo.co")
	t.Setenv("SMTP_USERNAME", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("VERIFICATION_CODE_KEY", strings.Repeat("k", MinVerificationCodeKeyBytes))
	t.Setenv("RATE_LIMIT_KEY", strings.Repeat("r", MinRateLimitKeyBytes))
	t.Setenv("TRUSTED_PROXIES", "")
	t.Setenv("API_DOCS", "")
}

// unsetEnv quita la variable durante la prueba. t.Setenv deja registrado el
// valor anterior para restaurarlo.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
}

func TestFromEnv_Valid(t *testing.T) {
	setValidEnv(t)

	cfg, err := fromEnv()
	if err != nil {
		t.Fatalf("fromEnv returned error: %v", err)
	}
	if cfg.SMTP.Host != "localhost" || cfg.SMTP.Port != 1025 || cfg.SMTP.From != "no-responder@ejemplo.co" {
		t.Fatalf("SMTP not loaded: %+v", cfg.SMTP)
	}
	if len(cfg.Verification.CodeKey) != MinVerificationCodeKeyBytes {
		t.Fatalf("code key not loaded")
	}
}

func TestFromEnv_RequiredValues(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
		want  error
	}{
		{"sin VERIFICATION_CODE_KEY", "VERIFICATION_CODE_KEY", "", ErrMissingCodeKey},
		{"VERIFICATION_CODE_KEY de 31 bytes", "VERIFICATION_CODE_KEY", strings.Repeat("k", MinVerificationCodeKeyBytes-1), ErrShortCodeKey},
		{"sin RATE_LIMIT_KEY", "RATE_LIMIT_KEY", "", ErrMissingRateKey},
		{"RATE_LIMIT_KEY de 31 bytes", "RATE_LIMIT_KEY", strings.Repeat("r", MinRateLimitKeyBytes-1), ErrShortRateKey},
		{"producción sin TRUSTED_PROXIES", "APP_ENV", "production", ErrMissingProxies},
		{"sin SMTP_HOST", "SMTP_HOST", "", ErrMissingSMTP},
		{"sin SMTP_PORT", "SMTP_PORT", "", ErrMissingSMTP},
		{"SMTP_PORT no numérico", "SMTP_PORT", "veinticinco", ErrMissingSMTP},
		{"sin SMTP_FROM", "SMTP_FROM", "", ErrMissingSMTP},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(tc.key, tc.value)

			cfg, err := fromEnv()
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if cfg != nil {
				t.Fatal("expected no config when a required value is invalid")
			}
		})
	}
}

func TestFromEnv_RequireTLSOnlyOffInDevelopment(t *testing.T) {
	cases := map[string]bool{
		"development": false,
		"production":  true,
		"test":        true,
		"staging":     true,
	}
	for env, want := range cases {
		t.Run(env, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv("APP_ENV", env)
			t.Setenv("TRUSTED_PROXIES", "none") // obligatoria en producción

			cfg, err := fromEnv()
			if err != nil {
				t.Fatalf("fromEnv returned error: %v", err)
			}
			if cfg.SMTP.RequireTLS != want {
				t.Fatalf("APP_ENV=%s: expected RequireTLS=%v, got %v", env, want, cfg.SMTP.RequireTLS)
			}
		})
	}
}

// Regresión: cmd/migrate solo lee la base, así que readEnv no puede exigir
// el SMTP ni la clave de los códigos (el job Migraciones no los define).
func TestReadEnv_DatabaseWithoutServerSecrets(t *testing.T) {
	for _, key := range []string{"VERIFICATION_CODE_KEY", "RATE_LIMIT_KEY", "TRUSTED_PROXIES", "SMTP_HOST", "SMTP_PORT", "SMTP_FROM"} {
		t.Setenv(key, "")
	}
	t.Setenv("APP_ENV", "production")
	// SPEC 08: un API_DOCS inválido tampoco puede impedir las migraciones.
	t.Setenv("API_DOCS", "yes")
	t.Setenv("DB_HOST", "db.local")
	t.Setenv("DB_PORT", "5433")
	t.Setenv("DB_NAME", "finanzas_test")

	got := readEnv().Database
	if got.Host != "db.local" || got.Port != 5433 || got.Name != "finanzas_test" {
		t.Fatalf("database config not loaded: host=%s port=%d name=%s", got.Host, got.Port, got.Name)
	}
}

// SPEC 04: las sesiones no usan JWT_*. El servidor arranca sin esas
// variables, y un .env antiguo que todavía las tenga no cambia nada.
func TestFromEnv_IgnoresLegacyTokenVariables(t *testing.T) {
	setValidEnv(t)
	t.Setenv("JWT_SECRET", "")
	t.Setenv("JWT_EXPIRES_IN", "")
	without, err := fromEnv()
	if err != nil {
		t.Fatalf("fromEnv without JWT_* returned error: %v", err)
	}

	t.Setenv("JWT_SECRET", "valor-antiguo")
	t.Setenv("JWT_EXPIRES_IN", "no-es-una-duracion")
	with, err := fromEnv()
	if err != nil {
		t.Fatalf("fromEnv with JWT_* returned error: %v", err)
	}
	if !reflect.DeepEqual(without, with) {
		t.Fatal("JWT_* must not change the configuration")
	}
}

func TestFromEnv_TrustedProxies(t *testing.T) {
	cases := []struct {
		name, env, value string
		want             []string
	}{
		{"desarrollo sin definir", "development", "", nil},
		{"producción, tráfico directo", "production", "none", nil},
		{"none sin importar mayúsculas", "production", " None ", nil},
		{"producción con proxies", "production", "10.0.0.1, 10.1.0.0/16", []string{"10.0.0.1", "10.1.0.0/16"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv("APP_ENV", tc.env)
			t.Setenv("TRUSTED_PROXIES", tc.value)

			cfg, err := fromEnv()
			if err != nil {
				t.Fatalf("fromEnv returned error: %v", err)
			}
			if !reflect.DeepEqual(cfg.Server.TrustedProxies, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, cfg.Server.TrustedProxies)
			}
		})
	}
}

// SPEC 08: /docs está apagado por defecto (C1) y no se puede encender en
// producción (C2). Solo se admiten exactamente "true" y "false".
func TestFromEnv_APIDocs(t *testing.T) {
	const absent = "<ausente>"
	cases := []struct {
		name, env, flag string
		want            bool
		wantErr         error
	}{
		{"ausente", "development", absent, false, nil},
		{"ausente sin APP_ENV", absent, absent, false, nil},
		{"vacía", "development", "", false, nil},
		{"vacía sin APP_ENV", absent, "", false, nil},
		{"false", "development", "false", false, nil},
		{"true", "development", "true", true, nil},
		{"true sin APP_ENV", absent, "true", true, nil},
		{"true en otro entorno", "staging", "true", true, nil},
		{"producción sin la variable", "production", absent, false, nil},
		{"producción vacía", "production", "", false, nil},
		{"producción false", "production", "false", false, nil},
		{"producción true", "production", "true", false, ErrDocsInProduction},
		{"producción inválida", "production", "1", false, ErrInvalidDocsFlag},
		{"1", "development", "1", false, ErrInvalidDocsFlag},
		{"0", "development", "0", false, ErrInvalidDocsFlag},
		{"yes", "development", "yes", false, ErrInvalidDocsFlag},
		{"TRUE", "development", "TRUE", false, ErrInvalidDocsFlag},
		{"False", "development", "False", false, ErrInvalidDocsFlag},
		{"true con espacios", "development", " true ", false, ErrInvalidDocsFlag},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv("TRUSTED_PROXIES", "none") // obligatoria en producción
			for key, value := range map[string]string{"APP_ENV": tc.env, "API_DOCS": tc.flag} {
				if value == absent {
					unsetEnv(t, key)
				} else {
					t.Setenv(key, value)
				}
			}

			cfg, err := fromEnv()
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected %v, got %v", tc.wantErr, err)
				}
				if cfg != nil {
					t.Fatal("expected no config when API_DOCS is rejected")
				}
				return
			}
			if err != nil {
				t.Fatalf("fromEnv returned error: %v", err)
			}
			if cfg.Docs.Enabled != tc.want {
				t.Fatalf("expected Enabled=%v, got %v", tc.want, cfg.Docs.Enabled)
			}
		})
	}
}

func TestReadEnv_InvalidAPIDocsStaysDisabled(t *testing.T) {
	for _, value := range []string{"1", "yes", "TRUE", " true "} {
		t.Setenv("API_DOCS", value)
		if readEnv().Docs.Enabled {
			t.Fatalf("API_DOCS=%q must not enable the docs", value)
		}
	}
}
