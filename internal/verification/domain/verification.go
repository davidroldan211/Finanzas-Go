package domain

import (
	"time"

	"github.com/google/uuid"
)

// Política del código de verificación (SPEC 02). Son reglas de producto,
// no configuración: cambiarlas es una decisión que pasa por una spec.
const (
	// PurposeEmailVerification es el propósito de un código que confirma
	// el correo de un usuario nuevo. La columna purpose permite reutilizar
	// la tabla para otros códigos.
	PurposeEmailVerification = "email_verification"
	// PurposeEmailChange es el propósito de un código que demuestra que un
	// correo pendiente es del usuario (SPEC 03). Verification.Email guarda
	// ese correo pendiente, no el que el usuario tiene hoy.
	PurposeEmailChange = "email_change"
	// PurposePasswordReset es el propósito de un código que permite poner
	// una contraseña nueva a quien olvidó la suya (SPEC 06).
	// Verification.Email guarda el correo al que se envió.
	PurposePasswordReset = "password_reset"
	// CodeDigits es el largo del código: "000000"–"999999".
	CodeDigits = 6
	// CodeTTL es cuánto vive un código desde que se genera.
	CodeTTL = 15 * time.Minute
	// MaxAttempts es cuántas veces se puede intentar un mismo código.
	MaxAttempts = 5
	// ResendCooldown es el tiempo mínimo entre dos códigos para el mismo
	// usuario y propósito.
	ResendCooldown = 60 * time.Second
)

// Verification es la entidad de dominio pura: sin tags de persistencia ni
// hooks de GORM. La identidad y el mapeo a tabla son responsabilidad del
// adaptador de salida (adapter/out/postgres).
//
// CodeHash es el único rastro del código: el código en claro nunca llega a
// esta entidad.
type Verification struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	Email         string
	Purpose       string
	CodeHash      string
	ExpiresAt     time.Time
	Attempts      int
	MaxAttempts   int
	CooldownUntil *time.Time // no se puede pedir otro código antes de esta hora
	UsedAt        *time.Time
	CreatedAt     time.Time
}

// NewVerification crea el código de un usuario para un propósito
// (PurposeEmailVerification, PurposeEmailChange o PurposePasswordReset),
// vigente desde now. La política es la misma para todos los propósitos.
func NewVerification(userID uuid.UUID, email, purpose, codeHash string, now time.Time) *Verification {
	v := &Verification{
		UserID:  userID,
		Email:   email,
		Purpose: purpose,
	}
	v.reset(codeHash, now)
	return v
}

// Renew reemplaza el código por uno nuevo, vigente desde now. El código
// anterior deja de servir porque su hash se sobrescribe. Devuelve
// ErrResendTooSoon, sin cambiar nada, si todavía no pasó el cooldown.
func (v *Verification) Renew(codeHash string, now time.Time) error {
	if v.CooldownUntil != nil && now.Before(*v.CooldownUntil) {
		return ErrResendTooSoon
	}
	v.reset(codeHash, now)
	return nil
}

// CanConfirm indica si el código todavía se puede intentar en now: no se
// usó, no venció y le quedan intentos.
func (v *Verification) CanConfirm(now time.Time) bool {
	return v.UsedAt == nil && now.Before(v.ExpiresAt) && v.Attempts < v.MaxAttempts
}

func (v *Verification) reset(codeHash string, now time.Time) {
	cooldownUntil := now.Add(ResendCooldown)
	v.CodeHash = codeHash
	v.ExpiresAt = now.Add(CodeTTL)
	v.Attempts = 0
	v.MaxAttempts = MaxAttempts
	v.CooldownUntil = &cooldownUntil
	v.UsedAt = nil
}
