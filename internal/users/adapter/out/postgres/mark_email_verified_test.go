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

func markEmailVerified(t *testing.T, conn *fakeConn) error {
	t.Helper()
	return newFakeRepo(t, conn).MarkEmailVerified(context.Background(), uuid.New(), time.Now())
}

// Una sola sentencia, que conserva una fecha anterior y solo alcanza a un
// usuario no eliminado.
func TestMarkEmailVerified_FillsOnlyTheDateOfLiveUser(t *testing.T) {
	conn := &fakeConn{rows: 1}
	if err := markEmailVerified(t, conn); err != nil {
		t.Fatalf("MarkEmailVerified returned error: %v", err)
	}

	if len(conn.sql) != 1 || !strings.HasPrefix(conn.sql[0], "UPDATE") {
		t.Fatalf("expected a single UPDATE, got %v", conn.sql)
	}
	set, where, ok := strings.Cut(conn.sql[0], " WHERE ")
	if !ok || strings.Count(set, "=") != 2 {
		t.Fatalf("expected an UPDATE of exactly two columns with WHERE, got %q", conn.sql[0])
	}
	for _, col := range []string{`"email_verified_at"=COALESCE(email_verified_at, `, `"updated_at"=`} {
		if !strings.Contains(set, col) {
			t.Fatalf("expected %s in %q", col, set)
		}
	}
	for _, cond := range []string{"id = ", `"deleted_at" IS NULL`} {
		if !strings.Contains(where, cond) {
			t.Fatalf("expected %s in %q", cond, where)
		}
	}
}

func TestMarkEmailVerified_TranslatesErrors(t *testing.T) {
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
			if err := markEmailVerified(t, tc.conn); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}
