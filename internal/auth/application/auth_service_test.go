package application

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
)

type stubUserFinder struct {
	findByEmailFunc func(ctx context.Context, email string) (*domain.Credentials, error)
}

func (s *stubUserFinder) FindByEmail(ctx context.Context, email string) (*domain.Credentials, error) {
	return s.findByEmailFunc(ctx, email)
}

type stubPasswordVerifier struct {
	matchesFunc func(plain, hash string) bool
}

func (s *stubPasswordVerifier) Matches(plain, hash string) bool {
	if s.matchesFunc != nil {
		return s.matchesFunc(plain, hash)
	}
	return true
}

const testDummyHash = "dummy-hash"

var activeCredentials = &domain.Credentials{
	UserID: ownerID, Email: "a@b.com", PasswordHash: "hashed", Role: "admin", Active: true, EmailVerified: true,
}

// loginService arma el servicio para probar Login; f registra qué sesiones
// se tocaron.
func loginService(finder *stubUserFinder, verifier *stubPasswordVerifier, f *fakeSessions) *authService {
	svc := NewAuthService(finder, verifier, testDummyHash, f, fakeSessionTokens{}, &fakeLimiter{}).(*authService)
	svc.now = func() time.Time { return enteredAt }
	return svc
}

// assertNoSession comprueba que un rechazo no abrió ni borró sesiones.
func assertNoSession(t *testing.T, f *fakeSessions, token string) {
	t.Helper()
	if len(f.calls) != 0 || token != "" {
		t.Fatalf("a rejected login must not touch sessions nor return a token, got %v, %q", f.calls, token)
	}
}

func TestLogin_Success_OpensSessionAndStoresOnlyTheHash(t *testing.T) {
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return activeCredentials, nil
	}}
	f := &fakeSessions{}

	got, err := loginService(finder, &stubPasswordVerifier{}, f).Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "secret1"})
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if got != presented {
		t.Fatalf("expected the generated token, got %q", got)
	}
	want := []string{"delete-expired " + ownerID.String(), "create " + ownerID.String()}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("expected %v, got %v", want, f.calls)
	}
	if *f.created != *domain.NewSession(ownerID, fakeSessionTokens{}.Hash(presented), enteredAt) {
		t.Fatalf("expected a new session with the token hash, got %+v", f.created)
	}
}

func TestLogin_UnknownEmail_And_WrongPassword_ReturnSameError(t *testing.T) {
	unknownEmail := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return nil, domain.ErrUserNotFound
	}}
	sessions := &fakeSessions{}
	svc1 := loginService(unknownEmail, &stubPasswordVerifier{}, sessions)
	got1, err1 := svc1.Login(context.Background(), in.LoginCommand{Email: "ghost@b.com", Password: "whatever"})

	wrongPassword := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return activeCredentials, nil
	}}
	svc2 := loginService(wrongPassword, &stubPasswordVerifier{matchesFunc: func(string, string) bool { return false }}, sessions)
	got2, err2 := svc2.Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "wrong"})

	if !errors.Is(err1, domain.ErrInvalidCredentials) || !errors.Is(err2, domain.ErrInvalidCredentials) {
		t.Fatalf("expected both to be ErrInvalidCredentials, got %v and %v", err1, err2)
	}
	assertNoSession(t, sessions, got1+got2)
}

func TestLogin_InactiveUser(t *testing.T) {
	inactive := &domain.Credentials{UserID: ownerID, Email: "a@b.com", PasswordHash: "hashed", Role: "user", Active: false}
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return inactive, nil
	}}
	sessions := &fakeSessions{}
	svc := loginService(finder, &stubPasswordVerifier{}, sessions)

	got, err := svc.Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "secret1"})
	if !errors.Is(err, domain.ErrUserInactive) {
		t.Fatalf("expected ErrUserInactive, got %v", err)
	}
	assertNoSession(t, sessions, got)
}

func TestLogin_SessionError_Propagates(t *testing.T) {
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return activeCredentials, nil
	}}
	f := &fakeSessions{err: errors.New("db down")}

	got, err := loginService(finder, &stubPasswordVerifier{}, f).Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "secret1"})
	if !errors.Is(err, f.err) || got != "" {
		t.Fatalf("expected the error and no token, got %q, %v", got, err)
	}
}

// --- SPEC 02: el login exige correo verificado ---

func TestLogin_EmailNotVerified(t *testing.T) {
	unverified := &domain.Credentials{UserID: ownerID, Email: "a@b.com", PasswordHash: "hashed", Role: "user", Active: true}
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return unverified, nil
	}}

	cases := []struct {
		name     string
		password bool
		want     error
	}{
		{"contraseña correcta: correo sin verificar", true, domain.ErrEmailNotVerified},
		{"contraseña incorrecta: 401 genérico, no revela el estado", false, domain.ErrInvalidCredentials},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verifier := &stubPasswordVerifier{matchesFunc: func(plain, hash string) bool { return tc.password }}
			sessions := &fakeSessions{}
			svc := loginService(finder, verifier, sessions)

			got, err := svc.Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "x"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			assertNoSession(t, sessions, got)
		})
	}
}

func TestLogin_UnknownEmail_StillVerifiesPassword(t *testing.T) {
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return nil, domain.ErrUserNotFound
	}}
	var calls int
	var gotPlain, gotHash string
	// Devuelve true: ni siquiera una coincidencia con el hash ficticio
	// puede autenticar a un usuario inexistente.
	verifier := &stubPasswordVerifier{matchesFunc: func(plain, hash string) bool {
		calls++
		gotPlain, gotHash = plain, hash
		return true
	}}
	sessions := &fakeSessions{}
	svc := loginService(finder, verifier, sessions)

	got, err := svc.Login(context.Background(), in.LoginCommand{Email: "ghost@b.com", Password: "whatever"})
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if calls != 1 || gotPlain != "whatever" || gotHash != testDummyHash {
		t.Fatalf("expected one Matches call against the dummy hash, got %d calls with (%q, %q)", calls, gotPlain, gotHash)
	}
	assertNoSession(t, sessions, got)
}

func TestLogin_UserFinderError_Propagates(t *testing.T) {
	boom := errors.New("database unavailable")
	finder := &stubUserFinder{findByEmailFunc: func(ctx context.Context, email string) (*domain.Credentials, error) {
		return nil, boom
	}}
	sessions := &fakeSessions{}
	svc := loginService(finder, &stubPasswordVerifier{}, sessions)

	got, err := svc.Login(context.Background(), in.LoginCommand{Email: "a@b.com", Password: "secret1"})
	if !errors.Is(err, boom) || errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("expected the finder error to propagate, got %v", err)
	}
	assertNoSession(t, sessions, got)
}
