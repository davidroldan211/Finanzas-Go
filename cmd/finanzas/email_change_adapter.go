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

// emailChangeAdapter implementa users/port/out.EmailChangeVerifier sobre el
// servicio de verification (SPEC 03). Vive en el composition root para que
// ningún módulo importe al otro, y traduce los errores de uno a los del
// otro. Los errores de infraestructura pasan sin cambios.
type emailChangeAdapter struct {
	verification verificationin.VerificationService
}

var _ usersout.EmailChangeVerifier = emailChangeAdapter{}

func (a emailChangeAdapter) Start(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error {
	err := a.verification.StartEmailChange(ctx, userID, newEmail, deliver)
	if errors.Is(err, verificationdomain.ErrResendTooSoon) {
		return usersdomain.ErrEmailChangeTooSoon
	}
	return err
}

func (a emailChangeAdapter) Confirm(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	newEmail, err := a.verification.ConfirmEmailChange(ctx, userID, code)
	if errors.Is(err, verificationdomain.ErrInvalidCode) {
		return "", usersdomain.ErrInvalidEmailCode
	}
	return newEmail, err
}
