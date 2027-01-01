package application

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"
	"finanzas-api/internal/verification/port/out"

	"github.com/google/uuid"
)

type verificationService struct {
	repo      out.VerificationRepository
	users     out.UserLookup
	codes     out.CodeGenerator
	sender    out.EmailSender
	confirmer out.EmailConfirmer
	now       func() time.Time
}

// NewVerificationService construye el puerto de entrada. Depende solo de
// puertos de salida: ni gin, ni gorm, ni SMTP, ni la clave de los códigos
// aparecen aquí.
func NewVerificationService(
	repo out.VerificationRepository,
	users out.UserLookup,
	codes out.CodeGenerator,
	sender out.EmailSender,
	confirmer out.EmailConfirmer,
) in.VerificationService {
	return &verificationService{
		repo: repo, users: users, codes: codes, sender: sender, confirmer: confirmer,
		now: time.Now,
	}
}

// Start crea el código del usuario recién registrado y lo envía. Si ya
// hubiera uno (no debería: el usuario es nuevo), Upsert lo reemplaza.
func (s *verificationService) Start(ctx context.Context, userID uuid.UUID, email string) error {
	email = normalizeEmail(email)
	if email == "" {
		return domain.ErrEmailRequired
	}
	if userID == uuid.Nil {
		return domain.ErrUserNotFound
	}

	code, err := s.codes.Generate()
	if err != nil {
		return err
	}
	v := domain.NewVerification(userID, email, s.codes.Hash(userID, code), s.now())
	if err := s.repo.Upsert(ctx, v); err != nil {
		return err
	}
	return s.sender.SendVerificationCode(ctx, email, code)
}

// Resend reemplaza el código y lo envía. Correo desconocido, ya verificado
// o en cooldown terminan en nil sin enviar nada (C6).
func (s *verificationService) Resend(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if email == "" {
		return domain.ErrEmailRequired
	}

	target, err := s.users.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if target.Verified {
		return nil
	}

	code, err := s.codes.Generate()
	if err != nil {
		return err
	}
	hash := s.codes.Hash(target.UserID, code)
	now := s.now()

	v, err := s.repo.FindByUser(ctx, target.UserID, domain.PurposeEmailVerification)
	switch {
	case errors.Is(err, domain.ErrVerificationNotFound):
		v = domain.NewVerification(target.UserID, target.Email, hash, now)
	case err != nil:
		return err
	default:
		if err := v.Renew(hash, now); errors.Is(err, domain.ErrResendTooSoon) {
			return nil
		}
		v.Email = target.Email
	}

	if err := s.repo.Upsert(ctx, v); err != nil {
		return err
	}
	return s.sender.SendVerificationCode(ctx, target.Email, code)
}

// Confirm sigue este orden (SPEC 02):
//  1. formato del código, usuario y código vigente: si algo falla, ErrInvalidCode;
//  2. contar el intento con un UPDATE atómico, antes de comparar (C4);
//  3. comparar en tiempo constante;
//  4. marcar el correo en users (C12) y, después, el código como usado.
//
// Si marcar el código falla después de verificar el correo, no se devuelve
// error: el usuario ya quedó verificado y otro Confirm con el mismo código
// falla porque el correo ya está verificado.
func (s *verificationService) Confirm(ctx context.Context, email, code string) error {
	email = normalizeEmail(email)
	if !isWellFormedCode(code) {
		return domain.ErrInvalidCode
	}

	target, err := s.users.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		return domain.ErrInvalidCode
	}
	if err != nil {
		return err
	}
	if target.Verified {
		return domain.ErrInvalidCode
	}

	v, err := s.repo.FindByUser(ctx, target.UserID, domain.PurposeEmailVerification)
	if errors.Is(err, domain.ErrVerificationNotFound) {
		return domain.ErrInvalidCode
	}
	if err != nil {
		return err
	}
	now := s.now()
	if !v.CanConfirm(now) {
		return domain.ErrInvalidCode
	}

	if _, err := s.repo.IncrementAttempts(ctx, v.ID); err != nil {
		if errors.Is(err, domain.ErrAttemptsExhausted) {
			return domain.ErrInvalidCode
		}
		return err
	}
	if !s.codes.Matches(target.UserID, code, v.CodeHash) {
		return domain.ErrInvalidCode
	}

	if err := s.confirmer.MarkEmailVerified(ctx, target.UserID); err != nil {
		return err
	}
	if err := s.repo.MarkUsed(ctx, v.ID, now); err != nil {
		// Solo el ID del código: nunca el correo ni el código (C2).
		log.Printf("verification: correo verificado pero no se pudo marcar el código %s como usado: %v", v.ID, err)
	}
	return nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// isWellFormedCode exige exactamente domain.CodeDigits dígitos ASCII. Un
// código mal formado no gasta intentos: se rechaza antes de tocar la base.
func isWellFormedCode(code string) bool {
	if len(code) != domain.CodeDigits {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
