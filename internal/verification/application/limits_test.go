package application

import (
	"bytes"
	"context"
	"errors"
	"log"
	"reflect"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"
)

const testIP = "203.0.113.7"

// fakeLimiter registra las llamadas como "operación regla=sujeto".
type fakeLimiter struct {
	calls            []string
	takeErr, backErr error
}

func (l *fakeLimiter) log(op string, keys []attempts.Key) {
	for _, k := range keys {
		l.calls = append(l.calls, op+" "+k.Rule.Name+"="+k.Subject)
	}
}
func (l *fakeLimiter) Take(ctx context.Context, keys ...attempts.Key) error {
	l.log("take", keys)
	return l.takeErr
}
func (l *fakeLimiter) GiveBack(ctx context.Context, keys ...attempts.Key) error {
	l.log("back", keys)
	return l.backErr
}

func requestCalls(email string) []string {
	return []string{"take code_request.account=" + email, "take code_request.ip=" + testIP}
}

func confirmCalls(op, email string) []string {
	return []string{op + " code_confirm.account=" + email, op + " code_confirm.ip=" + testIP}
}

// Con el tope alcanzado o el limitador caído no se busca al usuario ni se
// envía nada (C1, C8).
func TestLimiterRejects_NothingElseHappens(t *testing.T) {
	for name, limiterErr := range map[string]error{
		"tope":            &attempts.LimitError{RetryAfter: time.Minute},
		"limitador caído": errors.New("db down"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.limits.takeErr = limiterErr
			svc := newService(w)
			if err := svc.Resend(context.Background(), in.ResendCommand{Email: testEmail, ClientIP: testIP}); !errors.Is(err, limiterErr) {
				t.Fatalf("Resend: expected the limiter error, got %v", err)
			}
			if err := svc.Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); !errors.Is(err, limiterErr) {
				t.Fatalf("Confirm: expected the limiter error, got %v", err)
			}
			if len(w.calls) != 0 {
				t.Fatalf("expected no other port calls, got %v", w.calls)
			}
		})
	}
}

// Todo pedido cuenta igual, sin importar el estado del correo (C3).
func TestResend_EveryRequestCounts(t *testing.T) {
	cooldown := now.Add(30 * time.Second)
	for name, tc := range map[string]struct {
		setup func(w *world)
		email string
	}{
		"válido":      {func(w *world) {}, testEmail},
		"desconocido": {func(w *world) {}, "otro@ejemplo.co"},
		"verificado":  {func(w *world) { w.target.Verified = true }, testEmail},
		"en espera":   {func(w *world) { w.verification.CooldownUntil = &cooldown }, testEmail},
	} {
		w := newWorld()
		tc.setup(w)
		if err := newService(w).Resend(context.Background(), in.ResendCommand{Email: " " + strings.ToUpper(tc.email), ClientIP: testIP}); err != nil {
			t.Fatalf("%s: unexpected error %v", name, err)
		}
		if want := requestCalls(tc.email); !reflect.DeepEqual(w.limits.calls, want) {
			t.Fatalf("%s: expected %v, got %v", name, want, w.limits.calls)
		}
	}
}

func TestConfirm_OnlyWrongCodesStayCounted(t *testing.T) {
	taken, back := confirmCalls("take", testEmail), confirmCalls("back", testEmail)
	cases := []struct {
		name, email, code string
		setup             func(w *world)
		want              []string
	}{
		{"correcto: se devuelve", testEmail, "123456", func(w *world) {}, append(append([]string{}, taken...), back...)},
		{"incorrecto", testEmail, "000000", func(w *world) {}, taken},
		{"correo desconocido", "otro@ejemplo.co", "123456", func(w *world) {}, confirmCalls("take", "otro@ejemplo.co")},
		{"ya verificado", testEmail, "123456", func(w *world) { w.target.Verified = true }, taken},
		{"mal formado: no cuenta", testEmail, "12345", func(w *world) {}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			tc.setup(w)
			err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: tc.email, Code: tc.code, ClientIP: testIP})
			if (len(tc.want) == len(taken)+len(back)) != (err == nil) {
				t.Fatalf("unexpected result %v", err)
			}
			if err != nil && !errors.Is(err, domain.ErrInvalidCode) {
				t.Fatalf("expected ErrInvalidCode, got %v", err)
			}
			if !reflect.DeepEqual(w.limits.calls, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, w.limits.calls)
			}
		})
	}
}

func TestConfirm_GiveBackFails_StillConfirmsAndLogsOnlyRules(t *testing.T) {
	w := newWorld()
	w.limits.backErr = errors.New("falló con " + testEmail + " " + testIP)

	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); err != nil {
		t.Fatalf("expected the email to be confirmed, got %v", err)
	}
	if w.confirmed != userID {
		t.Fatal("expected the email to be marked as verified")
	}
	if out := buf.String(); !strings.Contains(out, "code_confirm.account") || strings.Contains(out, testEmail) || strings.Contains(out, testIP) {
		t.Fatalf("expected only rule names in the log, got %q", out)
	}
}
