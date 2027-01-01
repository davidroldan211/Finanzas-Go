package main

import (
	"context"
	"errors"

	usersdomain "finanzas-api/internal/users/domain"
	usersout "finanzas-api/internal/users/port/out"
	verificationdomain "finanzas-api/internal/verification/domain"
	verificationin "finanzas-api/internal/verification/port/in"

	"github.com/google/uuid"
)

// passwordResetAdapter implementa users/port/out.PasswordResetVerifier sobre
// el servicio de verification (SPEC 06). Como emailChangeAdapter, vive en el
// composition root y traduce los errores de un módulo a los del otro. Los
// errores de infraestructura pasan sin cambios.
type passwordResetAdapter struct {
	verification verificationin.VerificationService
}

var _ usersout.PasswordResetVerifier = passwordResetAdapter{}

func (a passwordResetAdapter) Start(ctx context.Context, userID uuid.UUID, email string) error {
	err := a.verification.StartPasswordReset(ctx, userID, email)
	if errors.Is(err, verificationdomain.ErrResendTooSoon) {
		return usersdomain.ErrPasswordResetTooSoon
	}
	return err
}

func (a passwordResetAdapter) Check(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error) {
	codeID, err := a.verification.CheckPasswordReset(ctx, userID, email, code)
	if errors.Is(err, verificationdomain.ErrInvalidCode) {
		return uuid.Nil, usersdomain.ErrInvalidResetCode
	}
	return codeID, err
}

func (a passwordResetAdapter) Spend(ctx context.Context, codeID uuid.UUID) error {
	err := a.verification.SpendCode(ctx, codeID)
	if errors.Is(err, verificationdomain.ErrInvalidCode) {
		return usersdomain.ErrInvalidResetCode
	}
	return err
}
