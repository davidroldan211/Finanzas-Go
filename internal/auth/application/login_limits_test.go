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

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/shared/attempts"
)

// fakeLimiter registra las llamadas como "operación regla=sujeto".
type fakeLimiter struct {
	calls            []string
	takeErr, backErr error
}

func (l *fakeLimiter) log(op string, keys ...attempts.Key) {
	for _, k := range keys {
		l.calls = append(l.calls, op+" "+k.Rule.Name+"="+strings.ReplaceAll(k.Subject, "\x00", "+"))
	}
}
func (l *fakeLimiter) Take(ctx context.Context, keys ...attempts.Key) error {
	l.log("take", keys...)
	return l.takeErr
}
func (l *fakeLimiter) GiveBack(ctx context.Context, keys ...attempts.Key) error {
	l.log("back", keys...)
	return l.backErr
}
func (l *fakeLimiter) Reset(ctx context.Context, key attempts.Key) error {
	l.log("reset", key)
	return l.backErr
}

var (
	takeCalls = []string{
		"take login.email_ip=a@b.com+203.0.113.7", "take login.email=a@b.com", "take login.ip=203.0.113.7",
	}
	forgiveCalls = []string{
		"back login.email=a@b.com", "back login.ip=203.0.113.7", "reset login.email_ip=a@b.com+203.0.113.7",
	}
)

// limitedLogin ejecuta un login y devuelve las llamadas al limitador y las
// veces que se consultó al usuario o se comparó la contraseña.
func limitedLogin(creds *domain.Credentials, matches bool, l *fakeLimiter) (got in.LoginResult, checks int, err error) {
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		checks++
		if creds == nil {
			return nil, domain.ErrUserNotFound
		}
		return creds, nil
	}}
	verifier := &stubPasswordVerifier{matchesFunc: func(string, string) bool { checks++; return matches }}
	svc := loginService(finder, verifier, &fakeSessions{})
	svc.limiter = l
	// Con mayúsculas y espacios: cambiar cómo se escribe no da más intentos.
	got, err = svc.Login(context.Background(), in.LoginCommand{Email: " A@B.com ", Password: "x", ClientIP: "203.0.113.7"})
	return got, checks, err
}

func TestLogin_LimitReached_ChecksNothing(t *testing.T) {
	l := &fakeLimiter{takeErr: &attempts.LimitError{RetryAfter: time.Minute}}
	got, checks, err := limitedLogin(activeCredentials, true, l)

	if got != (in.LoginResult{}) {
		t.Fatalf("expected an empty result, got %+v", got)
	}
	var limit *attempts.LimitError
	if !errors.As(err, &limit) || checks != 0 {
		t.Fatalf("expected a LimitError without any check, got %v after %d checks", err, checks)
	}
	if !reflect.DeepEqual(l.calls, takeCalls) {
		t.Fatalf("expected only %v, got %v", takeCalls, l.calls)
	}
}

func TestLogin_LimiterFails_ChecksNothing(t *testing.T) {
	boom := errors.New("db down")
	got, checks, err := limitedLogin(activeCredentials, true, &fakeLimiter{takeErr: boom})
	if !errors.Is(err, boom) || checks != 0 || got != (in.LoginResult{}) {
		t.Fatalf("expected the infra error without any check, got %v after %d checks", err, checks)
	}
}

// Un correo desconocido y una contraseña incorrecta dejan el intento
// contado, con las mismas llamadas (C3).
func TestLogin_Failures_KeepTheAttempt(t *testing.T) {
	for name, creds := range map[string]*domain.Credentials{"contraseña incorrecta": activeCredentials, "correo desconocido": nil} {
		l := &fakeLimiter{}
		if _, _, err := limitedLogin(creds, false, l); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("%s: expected ErrInvalidCredentials, got %v", name, err)
		}
		if !reflect.DeepEqual(l.calls, takeCalls) {
			t.Fatalf("%s: expected %v, got %v", name, takeCalls, l.calls)
		}
	}
}

// Con la contraseña correcta solo vuelve a cero el contador de correo e IP
// (C5), también si el usuario está inactivo o sin verificar.
func TestLogin_RightPassword_ForgivesTheAttempt(t *testing.T) {
	inactive, unverified := *activeCredentials, *activeCredentials
	inactive.Active, unverified.EmailVerified = false, false

	for name, tc := range map[string]struct {
		creds *domain.Credentials
		want  error
	}{
		"entra":         {activeCredentials, nil},
		"inactivo":      {&inactive, domain.ErrUserInactive},
		"sin verificar": {&unverified, domain.ErrEmailNotVerified},
	} {
		l := &fakeLimiter{}
		if _, _, err := limitedLogin(tc.creds, true, l); !errors.Is(err, tc.want) {
			t.Fatalf("%s: expected %v, got %v", name, tc.want, err)
		}
		if want := append(append([]string{}, takeCalls...), forgiveCalls...); !reflect.DeepEqual(l.calls, want) {
			t.Fatalf("%s: expected %v, got %v", name, want, l.calls)
		}
	}
}

func TestLogin_ForgiveFails_StillLogsInWithoutPersonalDataInLogs(t *testing.T) {
	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if _, _, err := limitedLogin(activeCredentials, true, &fakeLimiter{backErr: errors.New("falló a@b.com 203.0.113.7")}); err != nil {
		t.Fatalf("expected the login to go on, got %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "login.email_ip") || strings.Contains(out, "a@b.com") || strings.Contains(out, "203.0.113.7") {
		t.Fatalf("expected only rule names in the log, got %q", out)
	}
}
