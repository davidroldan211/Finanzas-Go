package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	usersdomain "finanzas-api/internal/users/domain"
	verificationdomain "finanzas-api/internal/verification/domain"
	verificationin "finanzas-api/internal/verification/port/in"

	"github.com/google/uuid"
)

// stubVerification solo implementa los métodos que usan los adaptadores.
type stubVerification struct {
	verificationin.VerificationService
	err error

	userID  uuid.UUID
	email   string
	deliver bool
	code    string
	codeID  uuid.UUID
}

func (s *stubVerification) StartPasswordReset(ctx context.Context, userID uuid.UUID, email string) error {
	s.userID, s.email = userID, email
	return s.err
}

func (s *stubVerification) CheckPasswordReset(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error) {
	s.userID, s.email, s.code = userID, email, code
	if s.err != nil {
		return uuid.Nil, s.err
	}
	return s.codeID, nil
}

func (s *stubVerification) SpendCode(ctx context.Context, codeID uuid.UUID) error {
	s.codeID = codeID
	return s.err
}

func (s *stubVerification) StartEmailChange(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error {
	s.userID, s.email, s.deliver = userID, newEmail, deliver
	return s.err
}

func (s *stubVerification) ConfirmEmailChange(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	s.userID, s.code = userID, code
	if s.err != nil {
		return "", s.err
	}
	return "nueva@ejemplo.co", nil
}

func TestEmailChangeAdapter_PassesArguments(t *testing.T) {
	id := uuid.New()
	for _, deliver := range []bool{true, false} {
		v := &stubVerification{}
		if err := (emailChangeAdapter{v}).Start(context.Background(), id, "nueva@ejemplo.co", deliver); err != nil {
			t.Fatalf("Start returned error: %v", err)
		}
		if v.userID != id || v.email != "nueva@ejemplo.co" || v.deliver != deliver {
			t.Fatalf("unexpected arguments: %+v", v)
		}
	}

	v := &stubVerification{}
	got, err := (emailChangeAdapter{v}).Confirm(context.Background(), id, "123456")
	if err != nil || got != "nueva@ejemplo.co" || v.userID != id || v.code != "123456" {
		t.Fatalf("unexpected result %q, %v with %+v", got, err, v)
	}
}

func TestEmailChangeAdapter_TranslatesErrors(t *testing.T) {
	boom := errors.New("db down")
	cases := []struct {
		name                   string
		err                    error
		wantStart, wantConfirm error
	}{
		{"espera mínima", fmt.Errorf("x: %w", verificationdomain.ErrResendTooSoon), usersdomain.ErrEmailChangeTooSoon, verificationdomain.ErrResendTooSoon},
		{"código inválido", fmt.Errorf("x: %w", verificationdomain.ErrInvalidCode), verificationdomain.ErrInvalidCode, usersdomain.ErrInvalidEmailCode},
		{"infraestructura", boom, boom, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := emailChangeAdapter{&stubVerification{err: tc.err}}
			if err := a.Start(context.Background(), uuid.New(), "nueva@ejemplo.co", true); !errors.Is(err, tc.wantStart) {
				t.Errorf("Start: expected %v, got %v", tc.wantStart, err)
			}
			got, err := a.Confirm(context.Background(), uuid.New(), "123456")
			if !errors.Is(err, tc.wantConfirm) || got != "" {
				t.Errorf("Confirm: expected %v and no email, got %q, %v", tc.wantConfirm, got, err)
			}
		})
	}
}
