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
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"
)

const testIP = "203.0.113.7"

// stubLimiter cuenta sin límite salvo que se le dé un error.
type stubLimiter struct {
	err   error
	taken []attempts.Key
}

func (l *stubLimiter) Take(ctx context.Context, keys ...attempts.Key) error {
	l.taken = append(l.taken, keys...)
	return l.err
}
func (l *stubLimiter) GiveBack(ctx context.Context, keys ...attempts.Key) error { return nil }
func (l *stubLimiter) Reset(ctx context.Context, key attempts.Key) error        { return nil }

// --- Registro ---

func register(l *stubLimiter, email string) (hashed bool, repo *stubUserRepository, err error) {
	repo = &stubUserRepository{}
	hasher := &stubPasswordHasher{hashFunc: func(string) (string, error) { hashed = true; return "h", nil }}
	svc := NewUserService(repo, hasher, &stubStarter{}, nil, nil, nil, nil, nil, nil, l)
	err = svc.Create(context.Background(), in.CreateUserCommand{
		Email: email, FirstName: "Ana", LastName: "Pérez", Password: acceptedPlain, ClientIP: testIP,
	})
	return hashed, repo, err
}

func TestCreate_CountsEveryValidRegistrationByIP(t *testing.T) {
	l := &stubLimiter{}
	if _, _, err := register(l, "ana@ejemplo.co"); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if want := []attempts.Key{attempts.RegisterIP.For(testIP)}; !reflect.DeepEqual(l.taken, want) {
		t.Fatalf("expected %v, got %v", want, l.taken)
	}
}

func TestCreate_LimitReachedOrLimiterDown_DoesNothing(t *testing.T) {
	for name, limiterErr := range map[string]error{
		"tope":            &attempts.LimitError{RetryAfter: time.Minute},
		"limitador caído": errors.New("db down"),
	} {
		hashed, repo, err := register(&stubLimiter{err: limiterErr}, "ana@ejemplo.co")
		if !errors.Is(err, limiterErr) {
			t.Fatalf("%s: expected the limiter error, got %v", name, err)
		}
		if hashed || repo.existsByEmailCalled || repo.saveCalled {
			t.Fatalf("%s: nothing must be hashed, looked up or saved", name)
		}
	}
}

func TestCreate_InvalidData_IsNotCounted(t *testing.T) {
	l := &stubLimiter{}
	var ve *domain.ValidationError
	if _, _, err := register(l, "no-es-un-correo"); !errors.As(err, &ve) {
		t.Fatalf("expected a ValidationError, got %v", err)
	}
	if len(l.taken) != 0 {
		t.Fatalf("expected nothing counted, got %v", l.taken)
	}
}

// --- Cambio de correo ---

// Con cada regla en su tope, la acción se detiene justo antes de lo que esa
// regla protege (C1).
func TestEmailChange_LimitReached_StopsBeforeTheAction(t *testing.T) {
	const (
		untilFirstCheck = "find,take:password.user"
		untilRequest    = untilFirstCheck + ",password,back:password.user,take:code_request.account+code_request.ip"
		untilConfirm    = "find,take:code_confirm.account+code_confirm.ip"
	)
	cases := []struct {
		rule    string
		confirm bool
		want    string
	}{
		{"password.user", false, untilFirstCheck},
		{"code_request.account", false, untilRequest},
		{"code_request.ip", false, untilRequest},
		{"code_confirm.account", true, untilConfirm},
		{"code_confirm.ip", true, untilConfirm},
	}
	for _, tc := range cases {
		t.Run(tc.rule, func(t *testing.T) {
			w := newChangeWorld()
			w.limitOn = tc.rule
			var err error
			if tc.confirm {
				err = w.confirm(w.self())
			} else {
				err = w.request(w.self(), pendingEmail, currentPlain)
			}
			var limit *attempts.LimitError
			if !errors.As(err, &limit) {
				t.Fatalf("expected a LimitError, got %v", err)
			}
			w.assertCalls(t, tc.want)
		})
	}
}

func TestEmailChange_LimiterDown_StopsBeforeTheAction(t *testing.T) {
	boom := errors.New("db down")
	w := newChangeWorld()
	w.takeErr = boom
	if err := w.request(w.self(), pendingEmail, currentPlain); !errors.Is(err, boom) {
		t.Fatalf("request: expected the infra error, got %v", err)
	}
	if err := w.confirm(w.self()); !errors.Is(err, boom) {
		t.Fatalf("confirm: expected the infra error, got %v", err)
	}
	w.assertCalls(t, "find,take:password.user,find,take:code_confirm.account+code_confirm.ip")
}

func TestEmailChange_CountsByUserAndIP(t *testing.T) {
	w := newChangeWorld()
	if err := w.request(w.self(), pendingEmail, currentPlain); err != nil {
		t.Fatal(err)
	}
	if err := w.confirm(w.self()); err != nil {
		t.Fatal(err)
	}
	id := w.user.ID.String()
	if want := []string{id, id, testIP, id, testIP}; !reflect.DeepEqual(w.subjects, want) {
		t.Fatalf("expected subjects %v, got %v", want, w.subjects)
	}
}

func TestEmailChange_GiveBackFails_StillWorksAndLogsOnlyRules(t *testing.T) {
	w := newChangeWorld()
	w.backErr = errors.New("falló con " + oldEmail + " " + testIP)

	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if err := w.request(w.self(), pendingEmail, currentPlain); err != nil {
		t.Fatalf("request: expected nil, got %v", err)
	}
	if err := w.confirm(w.self()); err != nil {
		t.Fatalf("confirm: expected nil, got %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "password.user") || !strings.Contains(out, "code_confirm.ip") {
		t.Fatalf("expected the rule names in the log, got %q", out)
	}
	for _, secret := range []string{"@", testIP, w.user.ID.String()} {
		if strings.Contains(out, secret) {
			t.Fatalf("log leaked %q: %q", secret, out)
		}
	}
}
