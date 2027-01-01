package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/verification/domain"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeConn captura el SQL que arma GORM y devuelve el resultado que pida la
// prueba, sin necesitar Postgres.
type fakeConn struct {
	rows int64
	err  error
	sql  string
}

func (c *fakeConn) ExecContext(ctx context.Context, query string, _ ...any) (sql.Result, error) {
	c.sql = query
	if c.err != nil {
		return nil, c.err
	}
	return driver.RowsAffected(c.rows), nil
}
func (c *fakeConn) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (c *fakeConn) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected query")
}
func (c *fakeConn) QueryRowContext(context.Context, string, ...any) *sql.Row { return nil }

func TestMarkUsed_OnlyIfUnused(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name string
		conn *fakeConn
		want error
	}{
		{"sin usar", &fakeConn{rows: 1}, nil},
		{"ya usado por otra petición", &fakeConn{rows: 0}, domain.ErrCodeAlreadyUsed},
		{"falla de la base", &fakeConn{err: boom}, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: tc.conn}), &gorm.Config{
				SkipDefaultTransaction: true,
				DisableAutomaticPing:   true,
				Logger:                 logger.Discard,
			})
			if err != nil {
				t.Fatal(err)
			}

			err = NewVerificationPostgresRepository(db).MarkUsed(context.Background(), uuid.New(), time.Now())

			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if !strings.Contains(tc.conn.sql, "used_at IS NULL") {
				t.Fatalf("expected the update to require an unused code, got %q", tc.conn.sql)
			}
		})
	}
}
