package application

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"finanzas-api/internal/shared/attempts"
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
	limiter   out.AttemptLimiter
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
	limiter out.AttemptLimiter,
) in.VerificationService {
	return &verificationService{
		repo: repo, users: users, codes: codes, sender: sender, confirmer: confirmer,
		limiter: limiter,
		now:     time.Now,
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
	v := domain.NewVerification(userID, email, domain.PurposeEmailVerification, s.codes.Hash(userID, code), s.now())
	if err := s.repo.Upsert(ctx, v); err != nil {
		return err
	}
	return s.sender.SendVerificationCode(ctx, email, code)
}

// Resend reemplaza el código y lo envía. Correo desconocido, ya verificado
// o en cooldown terminan en nil sin enviar nada (C6).
//
// Todo pedido se cuenta antes de buscar al usuario (SPEC 05): el tope llega
// igual para un correo que no existe.
func (s *verificationService) Resend(ctx context.Context, cmd in.ResendCommand) error {
	email := normalizeEmail(cmd.Email)
	if email == "" {
		return domain.ErrEmailRequired
	}
	err := s.limiter.Take(ctx,
		attempts.CodeRequestAccount.For(attempts.EmailSubject(email)),
		attempts.CodeRequestIP.For(attempts.IPSubject(cmd.ClientIP)))
	if err != nil {
		return err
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

	code, err := s.replaceCode(ctx, target.UserID, target.Email, domain.PurposeEmailVerification)
	if errors.Is(err, domain.ErrResendTooSoon) {
		return nil
	}
	if err != nil {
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
//
// Entre los pasos 1 y 2 hay un tope por correo y por IP (SPEC 05), que se
// suma a los 5 intentos de cada código. Se cuenta antes de buscar al
// usuario y se devuelve si el código era correcto.
func (s *verificationService) Confirm(ctx context.Context, cmd in.ConfirmCommand) error {
	email, code := normalizeEmail(cmd.Email), cmd.Code
	if !isWellFormedCode(code) {
		return domain.ErrInvalidCode
	}
	byAccount := attempts.CodeConfirmAccount.For(attempts.EmailSubject(email))
	byIP := attempts.CodeConfirmIP.For(attempts.IPSubject(cmd.ClientIP))
	if err := s.limiter.Take(ctx, byAccount, byIP); err != nil {
		return err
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

	now := s.now()
	v, err := s.checkCode(ctx, target.UserID, domain.PurposeEmailVerification, code, now)
	if err != nil {
		return err
	}

	if err := s.limiter.GiveBack(ctx, byAccount, byIP); err != nil {
		// Solo queda un intento contado de más.
		log.Printf("verification: no se pudo devolver el intento de las reglas %s y %s", byAccount.Rule.Name, byIP.Rule.Name)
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

// StartEmailChange guarda el código del correo pendiente y lo envía solo si
// deliver es true. Ambos casos hacen lo mismo salvo el envío, que es
// asíncrono: ni el cooldown ni la respuesta dependen de deliver (C5).
func (s *verificationService) StartEmailChange(ctx context.Context, userID uuid.UUID, newEmail string, deliver bool) error {
	newEmail = normalizeEmail(newEmail)
	if newEmail == "" {
		return domain.ErrEmailRequired
	}
	if userID == uuid.Nil {
		return domain.ErrUserNotFound
	}

	code, err := s.replaceCode(ctx, userID, newEmail, domain.PurposeEmailChange)
	if err != nil {
		return err
	}
	if !deliver {
		return nil
	}
	return s.sender.SendVerificationCode(ctx, newEmail, code)
}

// ConfirmEmailChange marca el código como usado antes de devolver el correo
// demostrado. Al revés que en Confirm, si marcarlo falla se devuelve el
// error y no el correo: así nadie cambia su correo con un código que
// todavía se puede volver a usar (C7). De dos confirmaciones simultáneas
// con el mismo código, MarkUsed solo deja pasar una.
func (s *verificationService) ConfirmEmailChange(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	if userID == uuid.Nil || !isWellFormedCode(code) {
		return "", domain.ErrInvalidCode
	}

	now := s.now()
	v, err := s.checkCode(ctx, userID, domain.PurposeEmailChange, code, now)
	if err != nil {
		return "", err
	}
	if err := s.repo.MarkUsed(ctx, v.ID, now); err != nil {
		if errors.Is(err, domain.ErrCodeAlreadyUsed) {
			return "", domain.ErrInvalidCode
		}
		return "", err
	}
	return v.Email, nil
}

// Las tres operaciones de recuperación (SPEC 06) no usan el limitador: sus
// topes de intentos los aplica users, que es quien recibe la petición.

// StartPasswordReset guarda el código de recuperación para el correo al que
// se envía y lo envía.
func (s *verificationService) StartPasswordReset(ctx context.Context, userID uuid.UUID, email string) error {
	email = normalizeEmail(email)
	if email == "" {
		return domain.ErrEmailRequired
	}
	if userID == uuid.Nil {
		return domain.ErrUserNotFound
	}

	code, err := s.replaceCode(ctx, userID, email, domain.PurposePasswordReset)
	if err != nil {
		return err
	}
	return s.sender.SendPasswordResetCode(ctx, email, code)
}

// CheckPasswordReset valida el código sin gastarlo: la contraseña nueva
// todavía puede ser rechazada, y entonces el código debe seguir sirviendo.
// Cada llamada cuenta un intento. Un código enviado a un correo que el
// usuario ya cambió no sirve (C6).
func (s *verificationService) CheckPasswordReset(ctx context.Context, userID uuid.UUID, email, code string) (uuid.UUID, error) {
	if userID == uuid.Nil || !isWellFormedCode(code) {
		return uuid.Nil, domain.ErrInvalidCode
	}

	v, err := s.checkCode(ctx, userID, domain.PurposePasswordReset, code, s.now())
	if err != nil {
		return uuid.Nil, err
	}
	if v.Email != normalizeEmail(email) {
		return uuid.Nil, domain.ErrInvalidCode
	}
	return v.ID, nil
}

// SpendCode marca el código como usado. De varias peticiones simultáneas con
// el mismo código, MarkUsed solo deja pasar una (C5).
func (s *verificationService) SpendCode(ctx context.Context, codeID uuid.UUID) error {
	if codeID == uuid.Nil {
		return domain.ErrInvalidCode
	}
	err := s.repo.MarkUsed(ctx, codeID, s.now())
	if errors.Is(err, domain.ErrCodeAlreadyUsed) {
		return domain.ErrInvalidCode
	}
	return err
}

// replaceCode genera un código, lo guarda hasheado para (userID, purpose) y
// lo devuelve en claro para enviarlo. Reemplaza el código y el correo que
// hubiera. Devuelve domain.ErrResendTooSoon, sin guardar nada, si no pasó
// el cooldown del código anterior.
func (s *verificationService) replaceCode(ctx context.Context, userID uuid.UUID, email, purpose string) (string, error) {
	code, err := s.codes.Generate()
	if err != nil {
		return "", err
	}
	hash := s.codes.Hash(userID, code)
	now := s.now()

	v, err := s.repo.FindByUser(ctx, userID, purpose)
	switch {
	case errors.Is(err, domain.ErrVerificationNotFound):
		v = domain.NewVerification(userID, email, purpose, hash, now)
	case err != nil:
		return "", err
	default:
		if err := v.Renew(hash, now); err != nil {
			return "", err
		}
		v.Email = email
	}

	if err := s.repo.Upsert(ctx, v); err != nil {
		return "", err
	}
	return code, nil
}

// checkCode valida code contra el código vigente de (userID, purpose) y lo
// devuelve. Cuenta el intento antes de comparar, en tiempo constante. Toda
// falla de negocio es domain.ErrInvalidCode. No lo marca como usado: eso
// lo decide quien llama. Buscar por propósito impide que un código de
// registro, de cambio de correo o de recuperación sirva para otra cosa
// (SPEC 03, C8; SPEC 06, C5).
func (s *verificationService) checkCode(ctx context.Context, userID uuid.UUID, purpose, code string, now time.Time) (*domain.Verification, error) {
	v, err := s.repo.FindByUser(ctx, userID, purpose)
	if errors.Is(err, domain.ErrVerificationNotFound) {
		return nil, domain.ErrInvalidCode
	}
	if err != nil {
		return nil, err
	}
	if !v.CanConfirm(now) {
		return nil, domain.ErrInvalidCode
	}

	if _, err := s.repo.IncrementAttempts(ctx, v.ID); err != nil {
		if errors.Is(err, domain.ErrAttemptsExhausted) {
			return nil, domain.ErrInvalidCode
		}
		return nil, err
	}
	if !s.codes.Matches(userID, code, v.CodeHash) {
		return nil, domain.ErrInvalidCode
	}
	return v, nil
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
