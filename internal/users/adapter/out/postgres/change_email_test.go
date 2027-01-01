package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/out"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeConn sustituye la conexión: captura el SQL que arma GORM y devuelve
// el resultado que pida la prueba, sin necesitar Postgres.
type fakeConn struct {
	rows int64
	err  error
	sql  []string
}

func (c *fakeConn) ExecContext(ctx context.Context, query string, _ ...any) (sql.Result, error) {
	c.sql = append(c.sql, query)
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

func newFakeRepo(t *testing.T, conn *fakeConn) out.UserRepository {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
		Logger:                 logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewUserPostgresRepository(db)
}

func changeEmail(t *testing.T, conn *fakeConn) error {
	t.Helper()
	return newFakeRepo(t, conn).ChangeEmail(context.Background(), uuid.New(), "nueva@ejemplo.co", time.Now())
}

func TestChangeEmail_UpdatesOnlyEmailOfLiveUser(t *testing.T) {
	conn := &fakeConn{rows: 1}
	if err := changeEmail(t, conn); err != nil {
		t.Fatalf("ChangeEmail returned error: %v", err)
	}

	if len(conn.sql) != 1 {
		t.Fatalf("expected one statement, got %v", conn.sql)
	}
	set, where, ok := strings.Cut(conn.sql[0], " WHERE ")
	if !ok || strings.Count(set, "=") != 3 {
		t.Fatalf("expected an UPDATE of exactly three columns with WHERE, got %q", conn.sql[0])
	}
	for _, col := range []string{`"email"=`, `"email_verified_at"=`, `"updated_at"=`} {
		if !strings.Contains(set, col) {
			t.Fatalf("expected %s in %q", col, set)
		}
	}
	if !strings.Contains(where, "id = ") || !strings.Contains(where, `"deleted_at" IS NULL`) {
		t.Fatalf("expected a filter by id and not deleted, got %q", where)
	}
}

func TestChangeEmail_TranslatesErrors(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name string
		conn *fakeConn
		want error
	}{
		{"correo ocupado", &fakeConn{err: fmt.Errorf("exec: %w", &pgconn.PgError{Code: "23505"})}, domain.ErrEmailTaken},
		{"sin filas", &fakeConn{rows: 0}, domain.ErrUserNotFound},
		{"falla de la base", &fakeConn{err: boom}, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := changeEmail(t, tc.conn); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

// Guardar un usuario leído antes de un cambio de correo no restaura el
// correo anterior (C3), ni la contraseña anterior si se leyó antes de
// recuperarla (SPEC 06, C8), ni deja sin verificar un correo que se
// confirmó después de la lectura. Tampoco restaura la moneda principal
// anterior (SPEC 07, C4).
func TestUpdate_NeverWritesEmailVerificationPasswordNorCurrency(t *testing.T) {
	conn := &fakeConn{rows: 1}
	u := &domain.User{ID: uuid.New(), Email: "anterior@ejemplo.co", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser}

	if err := newFakeRepo(t, conn).Update(context.Background(), u); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}

	if len(conn.sql) != 1 {
		t.Fatalf("expected one statement, got %v", conn.sql)
	}
	set, _, _ := strings.Cut(conn.sql[0], " WHERE ")
	if strings.Contains(set, `"email"=`) {
		t.Fatalf("Update must not write the email column: %q", set)
	}
	if strings.Contains(set, `"email_verified_at"=`) {
		t.Fatalf("Update must not write the email_verified_at column: %q", set)
	}
	if strings.Contains(set, `"password"=`) {
		t.Fatalf("Update must not write the password column: %q", set)
	}
	if strings.Contains(set, `"main_currency"=`) {
		t.Fatalf("Update must not write the main_currency column: %q", set)
	}
	// Los valores cero también se guardan: is_active=false desactiva.
	for _, col := range []string{"first_name", "last_name", "role", "is_active"} {
		if !strings.Contains(set, `"`+col+`"=`) {
			t.Fatalf("expected %s in %q", col, set)
		}
	}
}

func TestUpdate_NoRows_IsNotFoundAndDoesNotInsert(t *testing.T) {
	conn := &fakeConn{rows: 0}
	err := newFakeRepo(t, conn).Update(context.Background(), &domain.User{ID: uuid.New()})
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	if len(conn.sql) != 1 || !strings.HasPrefix(conn.sql[0], "UPDATE") {
		t.Fatalf("expected a single UPDATE and no INSERT, got %v", conn.sql)
	}
}
