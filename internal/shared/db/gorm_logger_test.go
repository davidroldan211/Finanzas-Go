package DataBase

import (
	"bytes"
	"database/sql"
	"log"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Ni una consulta fallida ni una en modo Debug dejan sus valores en el log.
func TestNewGormConfig_LogsQueriesWithoutValues(t *testing.T) {
	const email = "persona@example.com"

	// El puerto 1 no tiene servidor: la consulta falla y GORM la registra sin
	// necesitar Postgres.
	sqlDB, err := sql.Open("pgx", "host=127.0.0.1 port=1 user=u dbname=d sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	var logs bytes.Buffer
	cfg := newGormConfig(log.New(&logs, "", 0))
	cfg.DisableAutomaticPing = true
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), cfg)
	if err != nil {
		t.Fatal(err)
	}

	for name, tx := range map[string]*gorm.DB{"error": db, "debug": db.Debug()} {
		t.Run(name, func(t *testing.T) {
			logs.Reset()

			var ids []string
			if err := tx.Table("users").Where("email = ?", email).Pluck("id", &ids).Error; err == nil {
				t.Fatal("expected a connection error")
			}

			// Scan usa un registrador propio de GORM, con su propio filtro.
			var count int
			if err := tx.Raw("SELECT count(*) FROM users WHERE email = ?", email).Scan(&count).Error; err == nil {
				t.Fatal("expected a connection error")
			}

			if strings.Contains(logs.String(), email) {
				t.Errorf("log exposes a query value: %q", logs.String())
			}
			if strings.Count(logs.String(), "email = $1") < 2 {
				t.Errorf("expected parameterized SQL in log, got %q", logs.String())
			}
		})
	}
}
