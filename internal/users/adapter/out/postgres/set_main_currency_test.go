package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
)

func setMainCurrency(t *testing.T, conn *fakeConn) error {
	t.Helper()
	return newFakeRepo(t, conn).SetMainCurrency(context.Background(), uuid.New(), money.USD)
}

// Una sola sentencia, que escribe solo la moneda y solo alcanza a un usuario
// no eliminado.
func TestSetMainCurrency_UpdatesOnlyCurrencyOfLiveUser(t *testing.T) {
	conn := &fakeConn{rows: 1}
	if err := setMainCurrency(t, conn); err != nil {
		t.Fatalf("SetMainCurrency returned error: %v", err)
	}

	if len(conn.sql) != 1 || !strings.HasPrefix(conn.sql[0], "UPDATE") {
		t.Fatalf("expected a single UPDATE, got %v", conn.sql)
	}
	set, where, ok := strings.Cut(conn.sql[0], " WHERE ")
	if !ok || strings.Count(set, "=") != 2 {
		t.Fatalf("expected an UPDATE of exactly two columns with WHERE, got %q", conn.sql[0])
	}
	for _, col := range []string{`"main_currency"=`, `"updated_at"=`} {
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

func TestSetMainCurrency_TranslatesErrors(t *testing.T) {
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
			if err := setMainCurrency(t, tc.conn); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}
