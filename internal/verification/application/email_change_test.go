package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"

	"github.com/google/uuid"
)

const pendingEmail = "nueva@ejemplo.co"

// newEmailChangeWorld deja un cambio de correo pendiente con el código
// "123456", creado hace un minuto: el cooldown termina justo en now.
func newEmailChangeWorld() *world {
	w := newWorld()
	w.target.Verified = true
	w.verification = domain.NewVerification(userID, pendingEmail, domain.PurposeEmailChange, fakeCodes{w}.Hash(userID, "123456"), now.Add(-time.Minute))
	w.verification.ID = uuid.New()
	return w
}

// --- StartEmailChange ---

func TestStartEmailChange_StoresSameCodeAndSendsOnlyIfDeliver(t *testing.T) {
	for _, deliver := range []bool{true, false} {
		for _, previous := range []bool{true, false} {
			w := newEmailChangeWorld()
			if !previous {
				w.verification = nil
			}

			if err := newService(w).StartEmailChange(context.Background(), userID, " Otra@Ejemplo.co ", deliver); err != nil {
				t.Fatalf("deliver=%v previous=%v: unexpected error %v", deliver, previous, err)
			}

			v := w.upserted
			if v == nil || v.UserID != userID || v.Email != "otra@ejemplo.co" || v.Purpose != domain.PurposeEmailChange {
				t.Fatalf("deliver=%v previous=%v: unexpected stored code %+v", deliver, previous, v)
			}
			if v.CodeHash != (fakeCodes{w}).Hash(userID, w.code) {
				t.Fatalf("expected the hash of the new code, got %q", v.CodeHash)
			}
			if v.CooldownUntil == nil || !v.CooldownUntil.Equal(now.Add(domain.ResendCooldown)) {
				t.Fatalf("deliver=%v: expected the cooldown to start, got %v", deliver, v.CooldownUntil)
			}
			if deliver && (w.sendCount != 1 || w.sentTo != "otra@ejemplo.co" || w.sentCode != w.code) {
				t.Fatalf("expected one email to the new address, got sends=%d to=%q", w.sendCount, w.sentTo)
			}
			if !deliver && w.sendCount != 0 {
				t.Fatalf("expected no email with deliver=false, got %d", w.sendCount)
			}
		}
	}
}

func TestStartEmailChange_InCooldown_SameErrorWithAndWithoutDeliver(t *testing.T) {
	for _, deliver := range []bool{true, false} {
		w := newEmailChangeWorld()
		cooldown := now.Add(time.Second)
		w.verification.CooldownUntil = &cooldown

		err := newService(w).StartEmailChange(context.Background(), userID, pendingEmail, deliver)

		if !errors.Is(err, domain.ErrResendTooSoon) {
			t.Fatalf("deliver=%v: expected ErrResendTooSoon, got %v", deliver, err)
		}
		if w.upserted != nil || w.sendCount != 0 {
			t.Fatalf("deliver=%v: nothing must be saved or sent, got %v", deliver, w.calls)
		}
	}
}

func TestStartEmailChange_InvalidInput(t *testing.T) {
	w := newEmailChangeWorld()
	svc := newService(w)
	if err := svc.StartEmailChange(context.Background(), userID, " ", true); !errors.Is(err, domain.ErrEmailRequired) {
		t.Fatalf("expected ErrEmailRequired, got %v", err)
	}
	if err := svc.StartEmailChange(context.Background(), uuid.Nil, pendingEmail, true); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	if len(w.calls) != 0 {
		t.Fatalf("expected no port calls, got %v", w.calls)
	}
}

// --- ConfirmEmailChange ---

func TestConfirmEmailChange_ReturnsStoredEmailAfterMarkingUsed(t *testing.T) {
	w := newEmailChangeWorld()

	got, err := newService(w).ConfirmEmailChange(context.Background(), userID, "123456")

	if err != nil || got != pendingEmail {
		t.Fatalf("expected %q, got %q, %v", pendingEmail, got, err)
	}
	want := "find-verification,increment,matches,mark-used"
	if calls := strings.Join(w.calls, ","); calls != want {
		t.Fatalf("expected calls %s, got %s", want, calls)
	}
}

func TestConfirmEmailChange_EveryBusinessFailureIsErrInvalidCode(t *testing.T) {
	used := now.Add(-30 * time.Second)
	cases := []struct {
		name  string
		setup func(w *world)
		code  string
	}{
		{"sin código", func(w *world) { w.verification = nil }, "123456"},
		{"vencido", func(w *world) { w.verification.ExpiresAt = now }, "123456"},
		{"usado", func(w *world) { w.verification.UsedAt = &used }, "123456"},
		{"agotado", func(w *world) { w.verification.Attempts = domain.MaxAttempts }, "123456"},
		{"agotado al contar el intento", func(w *world) { w.incrementErr = domain.ErrAttemptsExhausted }, "123456"},
		{"mal formado", func(w *world) {}, "12a456"},
		{"incorrecto", func(w *world) {}, "000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newEmailChangeWorld()
			tc.setup(w)

			got, err := newService(w).ConfirmEmailChange(context.Background(), userID, tc.code)

			if !errors.Is(err, domain.ErrInvalidCode) || got != "" {
				t.Fatalf("expected ErrInvalidCode and no email, got %q, %v", got, err)
			}
			if strings.Contains(strings.Join(w.calls, ","), "mark-used") {
				t.Fatalf("the code must not be marked as used, got %v", w.calls)
			}
		})
	}
}

func TestConfirmEmailChange_FiveWrongAttemptsExhaustTheCode(t *testing.T) {
	w := newEmailChangeWorld()
	svc := newService(w)
	for i := 0; i < domain.MaxAttempts; i++ {
		if _, err := svc.ConfirmEmailChange(context.Background(), userID, "000000"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("attempt %d: expected ErrInvalidCode, got %v", i+1, err)
		}
	}
	if _, err := svc.ConfirmEmailChange(context.Background(), userID, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected the right code to be rejected after 5 failures, got %v", err)
	}
}

func TestConfirmEmailChange_MarkUsedFails_ReturnsErrorAndNoEmail(t *testing.T) {
	w := newEmailChangeWorld()
	w.markUsedErr = errors.New("db down")

	got, err := newService(w).ConfirmEmailChange(context.Background(), userID, "123456")

	if !errors.Is(err, w.markUsedErr) || got != "" {
		t.Fatalf("expected the infra error and no email, got %q, %v", got, err)
	}
}

// Otra petición usó el código entre la validación y MarkUsed (C7).
func TestConfirmEmailChange_CodeUsedConcurrently_IsErrInvalidCode(t *testing.T) {
	w := newEmailChangeWorld()
	w.markUsedErr = domain.ErrCodeAlreadyUsed

	got, err := newService(w).ConfirmEmailChange(context.Background(), userID, "123456")

	if !errors.Is(err, domain.ErrInvalidCode) || got != "" {
		t.Fatalf("expected ErrInvalidCode and no email, got %q, %v", got, err)
	}
}

// Un código de un propósito no sirve para otro (SPEC 03, C8; SPEC 06, C5),
// aunque el usuario y los dígitos sean los correctos.
func TestCodes_DoNotCrossPurposes(t *testing.T) {
	t.Run("código de registro en cambio de correo", func(t *testing.T) {
		w := newWorld()
		if _, err := newService(w).ConfirmEmailChange(context.Background(), userID, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
	})
	t.Run("código de cambio de correo en registro", func(t *testing.T) {
		w := newEmailChangeWorld()
		w.target.Verified = false // para llegar hasta la búsqueda del código
		if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
		if w.confirmed != uuid.Nil {
			t.Fatal("the email must not be marked as verified")
		}
	})
	t.Run("código de recuperación en registro", func(t *testing.T) {
		w := newResetWorld()
		w.target.Verified = false // para llegar hasta la búsqueda del código
		if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
		if w.confirmed != uuid.Nil {
			t.Fatal("the email must not be marked as verified")
		}
	})
	t.Run("código de recuperación en cambio de correo", func(t *testing.T) {
		w := newResetWorld()
		if _, err := newService(w).ConfirmEmailChange(context.Background(), userID, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
	})
	t.Run("código de registro en recuperación", func(t *testing.T) {
		w := newWorld()
		if _, err := newService(w).CheckPasswordReset(context.Background(), userID, testEmail, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
	})
	t.Run("código de cambio de correo en recuperación", func(t *testing.T) {
		w := newEmailChangeWorld()
		// Con el correo pendiente, solo el propósito impide que sirva.
		if _, err := newService(w).CheckPasswordReset(context.Background(), userID, pendingEmail, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("expected ErrInvalidCode, got %v", err)
		}
	})
}
