package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func TestNewVerification_SamePolicyForEveryPurpose(t *testing.T) {
	for _, purpose := range []string{PurposeEmailVerification, PurposeEmailChange, PurposePasswordReset} {
		t.Run(purpose, func(t *testing.T) {
			userID := uuid.New()
			v := NewVerification(userID, "ana@ejemplo.co", purpose, "hash-1", t0)

			if v.UserID != userID || v.Email != "ana@ejemplo.co" || v.Purpose != purpose {
				t.Fatalf("identity fields not set: %+v", v)
			}
			if v.CodeHash != "hash-1" {
				t.Fatalf("expected CodeHash hash-1, got %q", v.CodeHash)
			}
			if !v.ExpiresAt.Equal(t0.Add(15 * time.Minute)) {
				t.Fatalf("expected ExpiresAt now+15m, got %v", v.ExpiresAt)
			}
			if v.CooldownUntil == nil || !v.CooldownUntil.Equal(t0.Add(60*time.Second)) {
				t.Fatalf("expected CooldownUntil now+60s, got %v", v.CooldownUntil)
			}
			if v.Attempts != 0 || v.MaxAttempts != 5 || v.UsedAt != nil {
				t.Fatalf("expected 0/5 attempts and unused, got %+v", v)
			}
		})
	}
}

// Renovar un código no lo convierte en uno de otro propósito (SPEC 03, C8).
func TestRenew_KeepsPurpose(t *testing.T) {
	for _, purpose := range []string{PurposeEmailChange, PurposePasswordReset} {
		t.Run(purpose, func(t *testing.T) {
			v := NewVerification(uuid.New(), "ana@ejemplo.co", purpose, "hash-1", t0)

			if err := v.Renew("hash-2", t0.Add(ResendCooldown)); err != nil {
				t.Fatalf("Renew returned error: %v", err)
			}
			if v.Purpose != purpose {
				t.Fatalf("expected purpose %q, got %q", purpose, v.Purpose)
			}
		})
	}
}

func TestRenew_BeforeCooldown_ReturnsErrAndChangesNothing(t *testing.T) {
	v := NewVerification(uuid.New(), "ana@ejemplo.co", PurposeEmailVerification, "hash-1", t0)
	v.Attempts = 2
	before := *v

	err := v.Renew("hash-2", t0.Add(59*time.Second))

	if !errors.Is(err, ErrResendTooSoon) {
		t.Fatalf("expected ErrResendTooSoon, got %v", err)
	}
	if v.CodeHash != before.CodeHash || v.Attempts != before.Attempts ||
		!v.ExpiresAt.Equal(before.ExpiresAt) || !v.CooldownUntil.Equal(*before.CooldownUntil) {
		t.Fatalf("verification changed after a rejected Renew: before %+v, after %+v", before, *v)
	}
}

func TestRenew_AfterCooldown_ResetsEverything(t *testing.T) {
	v := NewVerification(uuid.New(), "ana@ejemplo.co", PurposeEmailVerification, "hash-1", t0)
	used := t0.Add(time.Minute)
	v.Attempts = 5
	v.UsedAt = &used
	later := t0.Add(60 * time.Second)

	if err := v.Renew("hash-2", later); err != nil {
		t.Fatalf("Renew returned error: %v", err)
	}
	if v.CodeHash != "hash-2" {
		t.Fatalf("expected new hash, got %q", v.CodeHash)
	}
	if v.Attempts != 0 || v.UsedAt != nil {
		t.Fatalf("expected attempts reset and unused, got attempts=%d usedAt=%v", v.Attempts, v.UsedAt)
	}
	if !v.ExpiresAt.Equal(later.Add(15*time.Minute)) || !v.CooldownUntil.Equal(later.Add(60*time.Second)) {
		t.Fatalf("expected expiry and cooldown from the renewal time, got %v / %v", v.ExpiresAt, v.CooldownUntil)
	}
}

func TestCanConfirm(t *testing.T) {
	used := t0.Add(time.Minute)
	cases := []struct {
		name   string
		mutate func(v *Verification)
		at     time.Time
		want   bool
	}{
		{"vigente y sin intentos", func(v *Verification) {}, t0.Add(time.Minute), true},
		{"un instante antes de vencer", func(v *Verification) {}, t0.Add(15*time.Minute - time.Nanosecond), true},
		{"vencido justo a los 15 minutos", func(v *Verification) {}, t0.Add(15 * time.Minute), false},
		{"ya usado", func(v *Verification) { v.UsedAt = &used }, t0.Add(2 * time.Minute), false},
		{"con 4 intentos todavía sirve", func(v *Verification) { v.Attempts = 4 }, t0.Add(time.Minute), true},
		{"con 5 intentos está agotado", func(v *Verification) { v.Attempts = 5 }, t0.Add(time.Minute), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := NewVerification(uuid.New(), "ana@ejemplo.co", PurposeEmailVerification, "hash", t0)
			tc.mutate(v)
			if got := v.CanConfirm(tc.at); got != tc.want {
				t.Fatalf("CanConfirm = %v, want %v", got, tc.want)
			}
		})
	}
}
