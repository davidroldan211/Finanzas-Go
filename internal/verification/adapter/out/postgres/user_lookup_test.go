package postgres

import (
	"errors"
	"testing"
	"time"

	"finanzas-api/internal/verification/domain"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestUserTargetModel_TableName(t *testing.T) {
	if got := (userTargetModel{}).TableName(); got != "users" {
		t.Fatalf("expected table name 'users', got %q", got)
	}
}

func TestToTarget(t *testing.T) {
	if toTarget(nil) != nil {
		t.Fatal("expected nil for a nil model")
	}

	id := uuid.New()
	verifiedAt := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		verifiedAt *time.Time
		want       bool
	}{
		{"sin verificar", nil, false},
		{"verificado", &verifiedAt, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := toTarget(&userTargetModel{ID: id, Email: "ana@ejemplo.co", EmailVerifiedAt: tc.verifiedAt})
			if got.UserID != id || got.Email != "ana@ejemplo.co" || got.Verified != tc.want {
				t.Fatalf("unexpected target: %+v", got)
			}
		})
	}
}

func TestTranslateNotFound(t *testing.T) {
	for _, sentinel := range []error{domain.ErrVerificationNotFound, domain.ErrUserNotFound} {
		if err := translateNotFound(gorm.ErrRecordNotFound, sentinel, "op"); !errors.Is(err, sentinel) {
			t.Fatalf("expected %v, got %v", sentinel, err)
		}
	}

	boom := errors.New("connection reset")
	err := translateNotFound(boom, domain.ErrUserNotFound, "verification: find user by email")
	if errors.Is(err, domain.ErrUserNotFound) || !errors.Is(err, boom) {
		t.Fatalf("expected a wrapped non-sentinel error, got %v", err)
	}
	if err.Error() != "verification: find user by email: connection reset" {
		t.Fatalf("unexpected message: %q", err.Error())
	}
}
