package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/out"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeDriver sustituye a Postgres: captura la última sentencia con sus
// argumentos y devuelve las filas o el error que pida la prueba.
type fakeDriver struct {
	columns []string
	row     []driver.Value // nil = sin filas
	err     error

	sql  string
	args []any
	n    int
}

func (d *fakeDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d *fakeDriver) Driver() driver.Driver                        { return nil }
func (d *fakeDriver) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *fakeDriver) Close() error              { return nil }
func (d *fakeDriver) Begin() (driver.Tx, error) { return nil, errors.New("unexpected tx") }

func (d *fakeDriver) capture(query string, args []driver.NamedValue) {
	d.sql, d.args = query, nil
	d.n++
	for _, a := range args {
		d.args = append(d.args, a.Value)
	}
}

func (d *fakeDriver) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	d.capture(query, args)
	return driver.RowsAffected(0), d.err
}

func (d *fakeDriver) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	d.capture(query, args)
	if d.err != nil {
		return nil, d.err
	}
	return &fakeRows{columns: d.columns, row: d.row}, nil
}

type fakeRows struct {
	columns []string
	row     []driver.Value
}

func (r *fakeRows) Columns() []string { return r.columns }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.row == nil {
		return io.EOF
	}
	copy(dest, r.row)
	r.row = nil
	return nil
}

func newRepo(t *testing.T, d *fakeDriver) out.SessionRepository {
	t.Helper()
	conn := sql.OpenDB(d)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
		Logger:                 logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewSessionRepository(db)
}

var (
	ctx     = context.Background()
	t0      = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	userID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	sessID  = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	columns = []string{"id", "user_id", "token_hash", "created_at", "last_used_at", "expires_at", "owner_role", "owner_active"}
)

func TestSessionRepository_WritesOnlyWhatItShould(t *testing.T) {
	const where = `DELETE FROM "sessions" WHERE `
	cases := []struct {
		name string
		call func(r out.SessionRepository) error
		sql  string
		args []any
	}{
		{"Touch", func(r out.SessionRepository) error { return r.Touch(ctx, sessID, t0) },
			`UPDATE "sessions" SET "last_used_at"=$1 WHERE id = $2`, []any{t0, sessID.String()}},
		{"Delete", func(r out.SessionRepository) error { return r.Delete(ctx, sessID) },
			where + `id = $1`, []any{sessID.String()}},
		{"DeleteAll", func(r out.SessionRepository) error { return r.DeleteAll(ctx, userID) },
			where + `user_id = $1`, []any{userID.String()}},
		{"DeleteOthers", func(r out.SessionRepository) error { return r.DeleteOthers(ctx, userID, sessID) },
			where + `user_id = $1 AND id <> $2`, []any{userID.String(), sessID.String()}},
		{"DeleteExpired", func(r out.SessionRepository) error { return r.DeleteExpired(ctx, userID, t0) },
			where + `user_id = $1 AND (expires_at <= $2 OR last_used_at <= $3)`,
			[]any{userID.String(), t0, t0.Add(-7 * 24 * time.Hour)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &fakeDriver{}
			// El driver responde 0 filas: tampoco así hay error ni INSERT.
			if err := tc.call(newRepo(t, d)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if d.n != 1 || d.sql != tc.sql || !reflect.DeepEqual(d.args, tc.args) {
				t.Fatalf("got %d statements, last %q %v\nwant %q %v", d.n, d.sql, d.args, tc.sql, tc.args)
			}

			boom := errors.New("db down")
			if err := tc.call(newRepo(t, &fakeDriver{err: boom})); !errors.Is(err, boom) {
				t.Fatalf("expected the infra error to propagate, got %v", err)
			}
		})
	}
}

func TestSessionRepository_Create_AssignsID(t *testing.T) {
	d := &fakeDriver{}
	s := domain.NewSession(userID, "hash", t0)
	if err := newRepo(t, d).Create(ctx, s); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if s.ID == uuid.Nil || !strings.HasPrefix(d.sql, `INSERT INTO "sessions"`) {
		t.Fatalf("expected an insert and an ID, got %q, %v", d.sql, s.ID)
	}
	want := []any{s.ID.String(), userID.String(), "hash", t0, t0, t0.Add(30 * 24 * time.Hour)}
	if !reflect.DeepEqual(d.args, want) {
		t.Fatalf("expected args %v, got %v", want, d.args)
	}
}

func TestSessionRepository_FindByTokenHash(t *testing.T) {
	d := &fakeDriver{columns: columns, row: []driver.Value{
		sessID.String(), userID.String(), "hash", t0, t0.Add(time.Hour), t0.Add(2 * time.Hour), "admin", true,
	}}

	s, owner, err := newRepo(t, d).FindByTokenHash(ctx, "hash")
	if err != nil {
		t.Fatalf("FindByTokenHash returned error: %v", err)
	}

	want := domain.Session{ID: sessID, UserID: userID, TokenHash: "hash", CreatedAt: t0, LastUsedAt: t0.Add(time.Hour), ExpiresAt: t0.Add(2 * time.Hour)}
	if *s != want || owner != (domain.SessionOwner{Role: "admin", Active: true}) {
		t.Fatalf("unexpected result %+v, %+v", s, owner)
	}
	if d.n != 1 || !strings.Contains(d.sql, "JOIN users ON users.id = sessions.user_id") || d.args[0] != "hash" {
		t.Fatalf("expected a single query joining users, got %d: %q %v", d.n, d.sql, d.args)
	}
}

func TestSessionRepository_FindByTokenHash_Errors(t *testing.T) {
	if _, _, err := newRepo(t, &fakeDriver{columns: columns}).FindByTokenHash(ctx, "hash"); !errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
	boom := errors.New("db down")
	_, _, err := newRepo(t, &fakeDriver{err: boom}).FindByTokenHash(ctx, "hash")
	if !errors.Is(err, boom) || errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("expected the infra error, got %v", err)
	}
}
