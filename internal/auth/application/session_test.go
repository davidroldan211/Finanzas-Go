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

	"github.com/google/uuid"
)

// fakeSessions es un repositorio en memoria que registra sus llamadas.
type fakeSessions struct {
	session *domain.Session // nil = token desconocido
	owner   domain.SessionOwner
	calls   []string
	created *domain.Session

	findErr, touchErr, createErr, err error
}

func (f *fakeSessions) log(parts ...string) { f.calls = append(f.calls, strings.Join(parts, " ")) }

func (f *fakeSessions) Create(ctx context.Context, s *domain.Session) error {
	f.log("create", s.UserID.String())
	f.created = s
	return errors.Join(f.createErr, f.err)
}
func (f *fakeSessions) FindByTokenHash(ctx context.Context, hash string) (*domain.Session, domain.SessionOwner, error) {
	f.log("find")
	if f.findErr != nil {
		return nil, domain.SessionOwner{}, f.findErr
	}
	if f.session == nil || f.session.TokenHash != hash {
		return nil, domain.SessionOwner{}, domain.ErrSessionNotFound
	}
	cp := *f.session
	return &cp, f.owner, nil
}
func (f *fakeSessions) Touch(ctx context.Context, id uuid.UUID, at time.Time) error {
	f.log("touch", id.String())
	if f.touchErr == nil {
		f.session.LastUsedAt = at
	}
	return f.touchErr
}
func (f *fakeSessions) Delete(ctx context.Context, id uuid.UUID) error {
	f.log("delete", id.String())
	return f.err
}
func (f *fakeSessions) DeleteAll(ctx context.Context, userID uuid.UUID) error {
	f.log("delete-all", userID.String())
	return f.err
}
func (f *fakeSessions) DeleteOthers(ctx context.Context, userID, keepID uuid.UUID) error {
	f.log("delete-others", userID.String(), keepID.String())
	return f.err
}
func (f *fakeSessions) DeleteExpired(ctx context.Context, userID uuid.UUID, now time.Time) error {
	f.log("delete-expired", userID.String())
	return f.err
}

// fakeSessionTokens usa un "hash" legible, distinto del token.
type fakeSessionTokens struct{ generateErr error }

func (g fakeSessionTokens) Generate() (string, error) {
	if g.generateErr != nil {
		return "", g.generateErr
	}
	return presented, nil
}
func (fakeSessionTokens) Hash(token string) string { return "sha(" + token + ")" }

const presented = "valor-de-prueba"

var (
	enteredAt = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	ownerID   = uuid.MustParse("11111111-1111-1111-1111-111111111111")
)

// newSessions deja una sesión abierta en enteredAt por un usuario activo.
func newSessions() *fakeSessions {
	s := domain.NewSession(ownerID, fakeSessionTokens{}.Hash(presented), enteredAt)
	s.ID = uuid.New()
	return &fakeSessions{session: s, owner: domain.SessionOwner{Role: "user", Active: true}}
}

func sessionService(f *fakeSessions, now time.Time) *authService {
	svc := NewAuthService(nil, nil, "", f, fakeSessionTokens{}, nil).(*authService)
	svc.now = func() time.Time { return now }
	return svc
}

func TestAuthenticate_ReturnsIdentityWithCurrentRole(t *testing.T) {
	f := newSessions()
	svc := sessionService(f, enteredAt.Add(time.Minute))

	for _, role := range []string{"admin", "user"} {
		f.owner.Role = role // el rol cambia en la base con la sesión abierta (C6)
		got, err := svc.Authenticate(context.Background(), presented)
		if err != nil {
			t.Fatalf("Authenticate returned error: %v", err)
		}
		if got != (domain.Identity{UserID: ownerID, SessionID: f.session.ID, Role: role}) {
			t.Fatalf("unexpected identity %+v", got)
		}
	}
}

func TestAuthenticate_EveryRejectionIsErrInvalidToken(t *testing.T) {
	const day = 24 * time.Hour
	cases := []struct {
		name  string
		setup func(f *fakeSessions)
		token string
		at    time.Time
	}{
		{"sin token", func(f *fakeSessions) {}, "", enteredAt},
		{"token desconocido", func(f *fakeSessions) {}, "otro", enteredAt},
		{"sesión cerrada", func(f *fakeSessions) { f.session = nil }, presented, enteredAt},
		{"7 días sin uso", func(f *fakeSessions) {}, presented, enteredAt.Add(7 * day)},
		{"30 días desde que entró", func(f *fakeSessions) { f.session.LastUsedAt = enteredAt.Add(30*day - time.Minute) }, presented, enteredAt.Add(30 * day)},
		{"dueño inactivo o eliminado", func(f *fakeSessions) { f.owner.Active = false }, presented, enteredAt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessions()
			tc.setup(f)
			got, err := sessionService(f, tc.at).Authenticate(context.Background(), tc.token)
			if !errors.Is(err, domain.ErrInvalidToken) || got != (domain.Identity{}) {
				t.Fatalf("expected ErrInvalidToken and no identity, got %+v, %v", got, err)
			}
			if strings.Contains(strings.Join(f.calls, ","), "touch") {
				t.Fatalf("a rejected session must not be extended, got %v", f.calls)
			}
		})
	}
}

func TestAuthenticate_InfraError_IsNotAnInvalidToken(t *testing.T) {
	boom := errors.New("db down")
	f := newSessions()
	f.findErr = boom
	_, err := sessionService(f, enteredAt).Authenticate(context.Background(), presented)
	if !errors.Is(err, boom) || errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("expected the infra error, got %v", err)
	}
}

func TestAuthenticate_TouchesAtMostOncePerHour(t *testing.T) {
	f := newSessions()
	touches := func() int { return strings.Count(strings.Join(f.calls, ","), "touch") }
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{59 * time.Minute, 0}, {time.Hour, 1}, {time.Hour + 59*time.Minute, 1}, {2 * time.Hour, 2}} {
		if _, err := sessionService(f, enteredAt.Add(step.after)).Authenticate(context.Background(), presented); err != nil {
			t.Fatalf("after %v: unexpected error %v", step.after, err)
		}
		if touches() != step.want {
			t.Fatalf("after %v: expected %d touches, got %v", step.after, step.want, f.calls)
		}
	}
}

func TestAuthenticate_TouchFails_StillAuthenticatesAndLogsOnlyTheID(t *testing.T) {
	f := newSessions()
	f.touchErr = errors.New("falló con " + presented + " y " + f.session.TokenHash)

	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	got, err := sessionService(f, enteredAt.Add(2*time.Hour)).Authenticate(context.Background(), presented)
	if err != nil || got.UserID != ownerID {
		t.Fatalf("expected the request to go on, got %+v, %v", got, err)
	}
	if out := buf.String(); !strings.Contains(out, f.session.ID.String()) || strings.Contains(out, presented) {
		t.Fatalf("expected a log line with only the session ID, got %q", out)
	}
}

func TestCloseSessions_TouchOnlyTheGivenUserOrSession(t *testing.T) {
	sessionID := uuid.New()
	actor := domain.Identity{UserID: ownerID, SessionID: sessionID, Role: "user"}
	cases := map[string]struct {
		call func(s *authService) error
		want string
	}{
		"Logout":       {func(s *authService) error { return s.Logout(context.Background(), actor) }, "delete " + sessionID.String()},
		"LogoutAll":    {func(s *authService) error { return s.LogoutAll(context.Background(), actor) }, "delete-all " + ownerID.String()},
		"RevokeAll":    {func(s *authService) error { return s.RevokeAll(context.Background(), ownerID) }, "delete-all " + ownerID.String()},
		"RevokeOthers": {func(s *authService) error { return s.RevokeOthers(context.Background(), ownerID, sessionID) }, "delete-others " + ownerID.String() + " " + sessionID.String()},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSessions()
			if err := tc.call(sessionService(f, enteredAt)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(f.calls, []string{tc.want}) {
				t.Fatalf("expected [%s], got %v", tc.want, f.calls)
			}

			f.err = errors.New("db down")
			if err := tc.call(sessionService(f, enteredAt)); !errors.Is(err, f.err) {
				t.Fatalf("expected the error to propagate, got %v", err)
			}
		})
	}
}
