package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	usersdomain "finanzas-api/internal/users/domain"
	verificationdomain "finanzas-api/internal/verification/domain"

	"github.com/google/uuid"
)

func TestPasswordResetAdapter_PassesArguments(t *testing.T) {
	ctx := context.Background()
	id, codeID := uuid.New(), uuid.New()

	v := &stubVerification{}
	if err := (passwordResetAdapter{v}).Start(ctx, id, "ana@ejemplo.co"); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if v.userID != id || v.email != "ana@ejemplo.co" {
		t.Fatalf("unexpected Start arguments: %+v", v)
	}

	v = &stubVerification{codeID: codeID}
	got, err := (passwordResetAdapter{v}).Check(ctx, id, "ana@ejemplo.co", "123456")
	if err != nil || got != codeID || v.userID != id || v.email != "ana@ejemplo.co" || v.code != "123456" {
		t.Fatalf("unexpected Check result %v, %v with %+v", got, err, v)
	}

	v = &stubVerification{}
	if err := (passwordResetAdapter{v}).Spend(ctx, codeID); err != nil || v.codeID != codeID {
		t.Fatalf("unexpected Spend result %v with %+v", err, v)
	}
}

func TestPasswordResetAdapter_TranslatesErrors(t *testing.T) {
	boom := errors.New("db down")
	tooSoon := fmt.Errorf("x: %w", verificationdomain.ErrResendTooSoon)
	invalid := fmt.Errorf("x: %w", verificationdomain.ErrInvalidCode)
	cases := []struct {
		name               string
		err                error
		wantStart, wantUse error // wantUse es el de Check y Spend
	}{
		{"espera mínima", tooSoon, usersdomain.ErrPasswordResetTooSoon, tooSoon},
		{"código inválido", invalid, invalid, usersdomain.ErrInvalidResetCode},
		{"infraestructura", boom, boom, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			a := passwordResetAdapter{&stubVerification{err: tc.err, codeID: uuid.New()}}
			if err := a.Start(ctx, uuid.New(), "ana@ejemplo.co"); !errors.Is(err, tc.wantStart) {
				t.Errorf("Start: expected %v, got %v", tc.wantStart, err)
			}
			got, err := a.Check(ctx, uuid.New(), "ana@ejemplo.co", "123456")
			if !errors.Is(err, tc.wantUse) || got != uuid.Nil {
				t.Errorf("Check: expected %v and no ID, got %v, %v", tc.wantUse, got, err)
			}
			if err := a.Spend(ctx, uuid.New()); !errors.Is(err, tc.wantUse) {
				t.Errorf("Spend: expected %v, got %v", tc.wantUse, err)
			}
		})
	}
}
