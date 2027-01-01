package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/verification/domain"

	"github.com/google/uuid"
)

// newResetWorld deja un usuario verificado con un código de recuperación
// "123456", creado hace un minuto: el cooldown termina justo en now.
func newResetWorld() *world {
	w := newWorld()
	w.target.Verified = true
	w.verification = domain.NewVerification(userID, testEmail, domain.PurposePasswordReset, fakeCodes{w}.Hash(userID, "123456"), now.Add(-time.Minute))
	w.verification.ID = uuid.New()
	return w
}

// --- StartPasswordReset ---

func TestStartPasswordReset_StoresHashAndSendsResetEmail(t *testing.T) {
	for _, previous := range []bool{true, false} {
		w := newResetWorld()
		if !previous {
			w.verification = nil
		}

		if err := newService(w).StartPasswordReset(context.Background(), userID, " Ana@Ejemplo.co "); err != nil {
			t.Fatalf("previous=%v: unexpected error %v", previous, err)
		}

		v := w.upserted
		if v == nil || v.UserID != userID || v.Email != testEmail || v.Purpose != domain.PurposePasswordReset {
			t.Fatalf("previous=%v: unexpected stored code %+v", previous, v)
		}
		assertHashStoredCodeSent(t, w)
		// send-reset es SendPasswordResetCode; send sería SendVerificationCode.
		want := "find-verification,upsert,send-reset"
		if calls := strings.Join(w.calls, ","); calls != want {
			t.Fatalf("previous=%v: expected calls %s, got %s", previous, want, calls)
		}
	}
}

func TestStartPasswordReset_InCooldown_SavesAndSendsNothing(t *testing.T) {
	w := newResetWorld()
	cooldown := now.Add(time.Second)
	w.verification.CooldownUntil = &cooldown

	err := newService(w).StartPasswordReset(context.Background(), userID, testEmail)

	if !errors.Is(err, domain.ErrResendTooSoon) {
		t.Fatalf("expected ErrResendTooSoon, got %v", err)
	}
	if w.upserted != nil || w.sendCount != 0 {
		t.Fatalf("nothing must be saved or sent, got %v", w.calls)
	}
}

func TestStartPasswordReset_InvalidInput(t *testing.T) {
	w := newResetWorld()
	svc := newService(w)
	if err := svc.StartPasswordReset(context.Background(), userID, " "); !errors.Is(err, domain.ErrEmailRequired) {
		t.Fatalf("expected ErrEmailRequired, got %v", err)
	}
	if err := svc.StartPasswordReset(context.Background(), uuid.Nil, testEmail); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
	if len(w.calls) != 0 {
		t.Fatalf("expected no port calls, got %v", w.calls)
	}
}

func TestStartPasswordReset_InfraErrorsPropagate(t *testing.T) {
	boom := errors.New("db down")
	cases := map[string]func(w *world){
		"buscar":  func(w *world) { w.findErr = boom },
		"guardar": func(w *world) { w.upsertErr = boom },
		"enviar":  func(w *world) { w.sendErr = boom },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			w := newResetWorld()
			setup(w)
			if err := newService(w).StartPasswordReset(context.Background(), userID, testEmail); !errors.Is(err, boom) {
				t.Fatalf("expected the infra error, got %v", err)
			}
			if name != "enviar" && w.sendCount != 0 {
				t.Fatalf("nothing must be sent if the code was not saved, got %v", w.calls)
			}
		})
	}
}

// --- CheckPasswordReset ---

// Validar no gasta el código: sirve otra vez (C5).
func TestCheckPasswordReset_ReturnsCodeIDWithoutSpendingIt(t *testing.T) {
	w := newResetWorld()
	svc := newService(w)

	for i := 1; i <= 2; i++ {
		w.calls = nil
		got, err := svc.CheckPasswordReset(context.Background(), userID, " Ana@Ejemplo.co ", "123456")

		if err != nil || got != w.verification.ID {
			t.Fatalf("check %d: expected %v, got %v, %v", i, w.verification.ID, got, err)
		}
		want := "find-verification,increment,matches"
		if calls := strings.Join(w.calls, ","); calls != want {
			t.Fatalf("check %d: expected calls %s, got %s", i, want, calls)
		}
		if w.verification.Attempts != i {
			t.Fatalf("check %d: expected %d attempts, got %d", i, i, w.verification.Attempts)
		}
	}
}

func TestCheckPasswordReset_EveryBusinessFailureIsErrInvalidCode(t *testing.T) {
	used := now.Add(-30 * time.Second)
	cases := []struct {
		name  string
		setup func(w *world)
		email string
		code  string
	}{
		{"sin código", func(w *world) { w.verification = nil }, testEmail, "123456"},
		{"vencido", func(w *world) { w.verification.ExpiresAt = now }, testEmail, "123456"},
		{"usado", func(w *world) { w.verification.UsedAt = &used }, testEmail, "123456"},
		{"agotado", func(w *world) { w.verification.Attempts = domain.MaxAttempts }, testEmail, "123456"},
		{"agotado al contar el intento", func(w *world) { w.incrementErr = domain.ErrAttemptsExhausted }, testEmail, "123456"},
		{"mal formado", func(w *world) {}, testEmail, "12a456"},
		{"incorrecto", func(w *world) {}, testEmail, "000000"},
		{"enviado a otro correo", func(w *world) { w.verification.Email = "anterior@ejemplo.co" }, testEmail, "123456"},
		{"correo vacío", func(w *world) {}, "", "123456"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newResetWorld()
			tc.setup(w)

			got, err := newService(w).CheckPasswordReset(context.Background(), userID, tc.email, tc.code)

			if !errors.Is(err, domain.ErrInvalidCode) || got != uuid.Nil {
				t.Fatalf("expected ErrInvalidCode and no ID, got %v, %v", got, err)
			}
			if strings.Contains(strings.Join(w.calls, ","), "mark-used") {
				t.Fatalf("the code must not be spent, got %v", w.calls)
			}
		})
	}
}

func TestCheckPasswordReset_MalformedInput_TouchesNoPort(t *testing.T) {
	cases := map[string]struct {
		id   uuid.UUID
		code string
	}{
		"sin usuario":  {uuid.Nil, "123456"},
		"5 dígitos":    {userID, "12345"},
		"7 dígitos":    {userID, "1234567"},
		"con letras":   {userID, "12a456"},
		"código vacío": {userID, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newResetWorld()

			got, err := newService(w).CheckPasswordReset(context.Background(), tc.id, testEmail, tc.code)

			if !errors.Is(err, domain.ErrInvalidCode) || got != uuid.Nil {
				t.Fatalf("expected ErrInvalidCode and no ID, got %v, %v", got, err)
			}
			if len(w.calls) != 0 {
				t.Fatalf("expected no port calls, got %v", w.calls)
			}
		})
	}
}

func TestCheckPasswordReset_FiveWrongAttemptsExhaustTheCode(t *testing.T) {
	w := newResetWorld()
	svc := newService(w)
	for i := 0; i < domain.MaxAttempts; i++ {
		if _, err := svc.CheckPasswordReset(context.Background(), userID, testEmail, "000000"); !errors.Is(err, domain.ErrInvalidCode) {
			t.Fatalf("attempt %d: expected ErrInvalidCode, got %v", i+1, err)
		}
	}
	if _, err := svc.CheckPasswordReset(context.Background(), userID, testEmail, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected the right code to be rejected after 5 failures, got %v", err)
	}
}

func TestCheckPasswordReset_InfraErrorsPropagate(t *testing.T) {
	boom := errors.New("db down")
	cases := map[string]func(w *world){
		"buscar":          func(w *world) { w.findErr = boom },
		"contar intentos": func(w *world) { w.incrementErr = boom },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			w := newResetWorld()
			setup(w)

			got, err := newService(w).CheckPasswordReset(context.Background(), userID, testEmail, "123456")

			if !errors.Is(err, boom) || errors.Is(err, domain.ErrInvalidCode) || got != uuid.Nil {
				t.Fatalf("expected the infra error and no ID, got %v, %v", got, err)
			}
		})
	}
}

// --- SpendCode ---

func TestSpendCode_OnlyOnce(t *testing.T) {
	w := newResetWorld()
	svc := newService(w)
	id := w.verification.ID

	if err := svc.SpendCode(context.Background(), id); err != nil {
		t.Fatalf("SpendCode returned error: %v", err)
	}
	if w.verification.UsedAt == nil || !w.verification.UsedAt.Equal(now) {
		t.Fatalf("expected the code to be spent at now, got %v", w.verification.UsedAt)
	}
	if err := svc.SpendCode(context.Background(), id); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode the second time, got %v", err)
	}
	if _, err := svc.CheckPasswordReset(context.Background(), userID, testEmail, "123456"); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected a spent code to be rejected, got %v", err)
	}
}

func TestSpendCode_NilID_TouchesNoPort(t *testing.T) {
	w := newResetWorld()
	if err := newService(w).SpendCode(context.Background(), uuid.Nil); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode, got %v", err)
	}
	if len(w.calls) != 0 {
		t.Fatalf("expected no port calls, got %v", w.calls)
	}
}

func TestSpendCode_InfraErrorPropagates(t *testing.T) {
	w := newResetWorld()
	w.markUsedErr = errors.New("db down")

	err := newService(w).SpendCode(context.Background(), w.verification.ID)

	if !errors.Is(err, w.markUsedErr) || errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected the infra error, got %v", err)
	}
}

// --- Topes ---

// Los topes de la recuperación los aplica users.
func TestPasswordReset_DoesNotUseTheLimiter(t *testing.T) {
	w := newResetWorld()
	svc := newService(w)

	if err := svc.StartPasswordReset(context.Background(), userID, testEmail); err != nil {
		t.Fatalf("StartPasswordReset returned error: %v", err)
	}
	id, err := svc.CheckPasswordReset(context.Background(), userID, testEmail, "123456")
	if err != nil {
		t.Fatalf("CheckPasswordReset returned error: %v", err)
	}
	if _, err := svc.CheckPasswordReset(context.Background(), userID, testEmail, "000000"); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode, got %v", err)
	}
	if err := svc.SpendCode(context.Background(), id); err != nil {
		t.Fatalf("SpendCode returned error: %v", err)
	}
	if len(w.limits.calls) != 0 {
		t.Fatalf("expected no limiter calls, got %v", w.limits.calls)
	}
}
