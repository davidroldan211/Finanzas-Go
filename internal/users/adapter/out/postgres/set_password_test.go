package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
)

const newHash = "hash-ficticio-nuevo"

func setPassword(t *testing.T, conn *fakeConn) error {
	t.Helper()
	return newFakeRepo(t, conn).SetPassword(context.Background(), uuid.New(), newHash, time.Now())
}

// La contraseña y la verificación del correo van en la misma sentencia, y
// solo sobre un usuario activo y no eliminado (SPEC 06, C1 y C9).
func TestSetPassword_UpdatesLiveActiveUserAndKeepsVerifiedDate(t *testing.T) {
	conn := &fakeConn{rows: 1}
	if err := setPassword(t, conn); err != nil {
		t.Fatalf("SetPassword returned error: %v", err)
	}

	if len(conn.sql) != 1 || !strings.HasPrefix(conn.sql[0], "UPDATE") {
		t.Fatalf("expected a single UPDATE, got %v", conn.sql)
	}
	set, where, ok := strings.Cut(conn.sql[0], " WHERE ")
	if !ok || strings.Count(set, "=") != 3 {
		t.Fatalf("expected an UPDATE of exactly three columns with WHERE, got %q", conn.sql[0])
	}
	for _, col := range []string{`"password"=`, `"email_verified_at"=COALESCE(email_verified_at, `, `"updated_at"=`} {
		if !strings.Contains(set, col) {
			t.Fatalf("expected %s in %q", col, set)
		}
	}
	for _, cond := range []string{"id = ", "is_active = ", `"deleted_at" IS NULL`} {
		if !strings.Contains(where, cond) {
			t.Fatalf("expected %s in %q", cond, where)
		}
	}
}

func TestSetPassword_TranslatesErrors(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name string
		conn *fakeConn
		want error
	}{
		{"sin filas", &fakeConn{rows: 0}, domain.ErrUserNotFound},
		{"falla de la base", &fakeConn{err: boom}, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := setPassword(t, tc.conn)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), newHash) {
				t.Fatalf("error must not contain the hash: %v", err)
			}
		})
	}
}
