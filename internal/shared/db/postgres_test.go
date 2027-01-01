package DataBase

import (
	"bytes"
	"io"
	"log"
	"os"
	"strings"
	"testing"

	"finanzas-api/config"

	"github.com/google/uuid"
)

// En development se registra a dónde se conecta, nunca la contraseña: ni en
// el log, ni en la salida estándar, ni en el error de conexión.
func TestNewPostgresDB_DoesNotExposePassword(t *testing.T) {
	password := uuid.NewString() // aleatoria: ningún secreto en el código

	var logs bytes.Buffer
	prevLog, prevStdout := log.Writer(), os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	log.SetOutput(&logs)
	os.Stdout = w
	t.Cleanup(func() {
		log.SetOutput(prevLog)
		os.Stdout = prevStdout
	})

	// El puerto 1 no tiene servidor: la conexión falla sin necesitar Postgres.
	_, connErr := NewPostgresDB(&config.Config{
		Database: config.DatabaseConfig{
			Host: "127.0.0.1", Port: 1, User: "u", Password: password, Name: "finanzas", SSLMode: "disable",
		},
		App: config.AppConfig{Environment: "development"},
	})

	_ = w.Close()
	stdout, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if connErr == nil {
		t.Fatal("expected a connection error")
	}

	for name, out := range map[string]string{
		"log": logs.String(), "stdout": string(stdout), "error": connErr.Error(),
	} {
		if strings.Contains(out, password) {
			t.Errorf("%s exposes the database password", name)
		}
	}
	if !strings.Contains(logs.String(), "127.0.0.1:1") {
		t.Errorf("expected host and port in log, got %q", logs.String())
	}
}
