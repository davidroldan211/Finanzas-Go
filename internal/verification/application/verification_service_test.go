package application

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"

	"github.com/google/uuid"
)

// --- Dobles de los puertos de salida ---

// world es el estado compartido de los dobles: un usuario, su código y el
// registro de llamadas en orden.
type world struct {
	calls []string

	target    *domain.Target // nil = correo desconocido
	lookupErr error

	verification *domain.Verification // nil = sin código
	upserted     *domain.Verification
	incrementErr error
	markUsedErr  error
	findErr      error
	upsertErr    error
	sendErr      error

	sentTo, sentCode string
	sendCount        int

	confirmed  uuid.UUID
	confirmErr error

	code string // lo que devuelve Generate

	limits fakeLimiter // registra aparte, en limits_test.go
}

func (w *world) log(c string) { w.calls = append(w.calls, c) }

type fakeRepo struct{ w *world }

func (r fakeRepo) FindByUser(ctx context.Context, userID uuid.UUID, purpose string) (*domain.Verification, error) {
	r.w.log("find-verification")
	if r.w.findErr != nil {
		return nil, r.w.findErr
	}
	if r.w.verification == nil || r.w.verification.Purpose != purpose {
		return nil, domain.ErrVerificationNotFound
	}
	cp := *r.w.verification
	return &cp, nil
}
func (r fakeRepo) Upsert(ctx context.Context, v *domain.Verification) error {
	r.w.log("upsert")
	if r.w.upsertErr != nil {
		return r.w.upsertErr
	}
	cp := *v
	r.w.upserted = &cp
	return nil
}
func (r fakeRepo) IncrementAttempts(ctx context.Context, id uuid.UUID) (int, error) {
	r.w.log("increment")
	if r.w.incrementErr != nil {
		return 0, r.w.incrementErr
	}
	r.w.verification.Attempts++
	return r.w.verification.Attempts, nil
}
func (r fakeRepo) MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	r.w.log("mark-used")
	if r.w.markUsedErr != nil {
		return r.w.markUsedErr
	}
	// Como el repositorio real: solo se marca un código que existe y que
	// nadie usó.
	v := r.w.verification
	if v == nil || v.ID != id || v.UsedAt != nil {
		return domain.ErrCodeAlreadyUsed
	}
	v.UsedAt = &at
	return nil
}

type fakeLookup struct{ w *world }

func (l fakeLookup) FindByEmail(ctx context.Context, email string) (*domain.Target, error) {
	l.w.log("find-user")
	if l.w.lookupErr != nil {
		return nil, l.w.lookupErr
	}
	if l.w.target == nil || l.w.target.Email != email {
		return nil, domain.ErrUserNotFound
	}
	cp := *l.w.target
	return &cp, nil
}

// fakeCodes usa un "hash" legible para las pruebas, pero distinto del
// código: así se puede comprobar que nunca se persiste el código en claro.
type fakeCodes struct{ w *world }

func (c fakeCodes) Generate() (string, error) { return c.w.code, nil }
func (c fakeCodes) Hash(userID uuid.UUID, code string) string {
	return "hmac(" + userID.String() + ":" + code + ")"
}
func (c fakeCodes) Matches(userID uuid.UUID, code, hash string) bool {
	c.w.log("matches")
	return c.Hash(userID, code) == hash
}

type fakeSender struct{ w *world }

func (s fakeSender) SendVerificationCode(ctx context.Context, to, code string) error {
	return s.record("send", to, code)
}
func (s fakeSender) SendPasswordResetCode(ctx context.Context, to, code string) error {
	return s.record("send-reset", to, code)
}
func (s fakeSender) record(call, to, code string) error {
	s.w.log(call)
	s.w.sentTo, s.w.sentCode = to, code
	s.w.sendCount++
	return s.w.sendErr
}

type fakeConfirmer struct{ w *world }

func (c fakeConfirmer) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error {
	c.w.log("mark-email-verified")
	c.w.confirmed = userID
	return c.w.confirmErr
}

var (
	now    = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	userID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

const testEmail = "ana@ejemplo.co"

// newWorld deja un usuario sin verificar con un código vigente "123456"
// creado hace un minuto: su cooldown de 60 s termina justo en now, así que
// ya se puede reenviar.
func newWorld() *world {
	w := &world{code: "654321", target: &domain.Target{UserID: userID, Email: testEmail}}
	w.verification = domain.NewVerification(userID, testEmail, domain.PurposeEmailVerification, fakeCodes{w}.Hash(userID, "123456"), now.Add(-time.Minute))
	w.verification.ID = uuid.New()
	return w
}

func newService(w *world) *verificationService {
	svc := NewVerificationService(fakeRepo{w}, fakeLookup{w}, fakeCodes{w}, fakeSender{w}, fakeConfirmer{w}, &w.limits).(*verificationService)
	svc.now = func() time.Time { return now }
	return svc
}

// --- Confirm ---

func TestConfirm_Success_OrderOfOperations(t *testing.T) {
	w := newWorld()

	if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: " Ana@Ejemplo.co ", Code: "123456", ClientIP: testIP}); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}

	want := []string{"find-user", "find-verification", "increment", "matches", "mark-email-verified", "mark-used"}
	if strings.Join(w.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("expected calls %v, got %v", want, w.calls)
	}
	if w.confirmed != userID {
		t.Fatalf("expected MarkEmailVerified(%v), got %v", userID, w.confirmed)
	}
}

func TestConfirm_EveryBusinessFailureIsErrInvalidCode(t *testing.T) {
	used := now.Add(-30 * time.Second)
	cases := []struct {
		name  string
		setup func(w *world)
		email string
		code  string
	}{
		{"correo desconocido", func(w *world) {}, "otro@ejemplo.co", "123456"},
		{"usuario eliminado (lookup no lo encuentra)", func(w *world) { w.target = nil }, testEmail, "123456"},
		{"correo ya verificado", func(w *world) { w.target.Verified = true }, testEmail, "123456"},
		{"sin código", func(w *world) { w.verification = nil }, testEmail, "123456"},
		{"código vencido", func(w *world) { w.verification.ExpiresAt = now }, testEmail, "123456"},
		{"código usado", func(w *world) { w.verification.UsedAt = &used }, testEmail, "123456"},
		{"código agotado", func(w *world) { w.verification.Attempts = domain.MaxAttempts }, testEmail, "123456"},
		{"formato: 5 dígitos", func(w *world) {}, testEmail, "12345"},
		{"formato: 7 dígitos", func(w *world) {}, testEmail, "1234567"},
		{"formato: letras", func(w *world) {}, testEmail, "12a456"},
		{"formato: vacío", func(w *world) {}, testEmail, ""},
		{"código incorrecto", func(w *world) {}, testEmail, "000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			tc.setup(w)

			err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: tc.email, Code: tc.code, ClientIP: testIP})

			if !errors.Is(err, domain.ErrInvalidCode) {
				t.Fatalf("expected ErrInvalidCode, got %v", err)
			}
			for _, c := range w.calls {
				if c == "mark-email-verified" || c == "mark-used" {
					t.Fatalf("nothing must be marked on failure, got calls %v", w.calls)
				}
			}
		})
	}
}

func TestConfirm_MalformedCode_DoesNotSpendAttempts(t *testing.T) {
	w := newWorld()
	_ = newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "abc", ClientIP: testIP})
	if len(w.calls) != 0 {
		t.Fatalf("expected no port calls for a malformed code, got %v", w.calls)
	}
}

func TestConfirm_AttemptsExhaustedOnIncrement_RejectsCorrectCode(t *testing.T) {
	w := newWorld()
	w.incrementErr = domain.ErrAttemptsExhausted

	err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP})

	if !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode even with the right code, got %v", err)
	}
	for _, c := range w.calls {
		if c == "matches" {
			t.Fatalf("the code must not be compared after attempts are exhausted, got %v", w.calls)
		}
	}
}

func TestConfirm_WrongCodeStillCountsTheAttempt(t *testing.T) {
	w := newWorld()
	_ = newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "000000", ClientIP: testIP})
	if w.verification.Attempts != 1 {
		t.Fatalf("expected the failed attempt to be counted, got %d", w.verification.Attempts)
	}
}

func TestConfirm_InfraErrorsPropagate(t *testing.T) {
	boom := errors.New("db down")
	cases := map[string]func(w *world){
		"lookup":    func(w *world) { w.lookupErr = boom },
		"increment": func(w *world) { w.incrementErr = boom },
		"confirmer": func(w *world) { w.confirmErr = boom },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			setup(w)
			if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); !errors.Is(err, boom) {
				t.Fatalf("expected infra error to propagate, got %v", err)
			}
		})
	}
}

func TestConfirm_MarkUsedFails_StillNilAndLogsWithoutEmailOrCode(t *testing.T) {
	w := newWorld()
	w.markUsedErr = errors.New("db down")
	var buf bytes.Buffer
	prev, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(prevFlags) })

	if err := newService(w).Confirm(context.Background(), in.ConfirmCommand{Email: testEmail, Code: "123456", ClientIP: testIP}); err != nil {
		t.Fatalf("expected nil once the email is verified, got %v", err)
	}
	if out := buf.String(); out == "" || strings.Contains(out, testEmail) || strings.Contains(out, "123456") {
		t.Fatalf("expected a log line without email or code, got %q", out)
	}
}

// --- Resend ---

func TestResend_SilentCases_DoNotSend(t *testing.T) {
	cases := map[string]struct {
		setup func(w *world)
		email string
	}{
		"correo desconocido": {func(w *world) {}, "otro@ejemplo.co"},
		"ya verificado":      {func(w *world) { w.target.Verified = true }, testEmail},
		"en cooldown": {func(w *world) {
			cooldown := now.Add(30 * time.Second)
			w.verification.CooldownUntil = &cooldown
		}, testEmail},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			tc.setup(w)

			if err := newService(w).Resend(context.Background(), in.ResendCommand{Email: tc.email, ClientIP: testIP}); err != nil {
				t.Fatalf("expected nil, got %v", err)
			}
			if w.sendCount != 0 || w.upserted != nil {
				t.Fatalf("expected nothing sent or saved, got sends=%d upserted=%v", w.sendCount, w.upserted)
			}
		})
	}
}

func TestResend_AfterCooldown_ReplacesCodeAndSends(t *testing.T) {
	w := newWorld()
	oldHash := w.verification.CodeHash

	if err := newService(w).Resend(context.Background(), in.ResendCommand{Email: testEmail, ClientIP: testIP}); err != nil {
		t.Fatalf("Resend returned error: %v", err)
	}
	if w.upserted == nil || w.upserted.CodeHash == oldHash || w.upserted.ID != w.verification.ID {
		t.Fatalf("expected the same row with a new hash, got %+v", w.upserted)
	}
	if w.upserted.Attempts != 0 || !w.upserted.ExpiresAt.Equal(now.Add(domain.CodeTTL)) {
		t.Fatalf("expected attempts reset and new expiry, got %+v", w.upserted)
	}
	assertHashStoredCodeSent(t, w)
}

func TestResend_WithoutPreviousCode_CreatesOne(t *testing.T) {
	w := newWorld()
	w.verification = nil

	if err := newService(w).Resend(context.Background(), in.ResendCommand{Email: testEmail, ClientIP: testIP}); err != nil {
		t.Fatalf("Resend returned error: %v", err)
	}
	if w.upserted == nil || w.upserted.UserID != userID || w.upserted.Purpose != domain.PurposeEmailVerification {
		t.Fatalf("expected a new verification for the user, got %+v", w.upserted)
	}
	assertHashStoredCodeSent(t, w)
}

// --- Start ---

func TestStart_StoresHashAndSendsCode(t *testing.T) {
	w := newWorld()
	w.verification = nil

	if err := newService(w).Start(context.Background(), userID, " Ana@Ejemplo.co"); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	if w.upserted == nil || w.upserted.UserID != userID || w.upserted.Email != testEmail {
		t.Fatalf("expected a verification for the user, got %+v", w.upserted)
	}
	assertHashStoredCodeSent(t, w)
}

func TestStart_InvalidInput(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	if err := svc.Start(context.Background(), userID, "  "); !errors.Is(err, domain.ErrEmailRequired) {
		t.Fatalf("expected ErrEmailRequired, got %v", err)
	}
	if err := svc.Start(context.Background(), uuid.Nil, testEmail); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound for a nil userID, got %v", err)
	}
	if w.sendCount != 0 {
		t.Fatal("nothing must be sent on invalid input")
	}
}

// assertHashStoredCodeSent comprueba C1 y C2: lo persistido es el hash y el
// código en claro solo llega al EmailSender.
func assertHashStoredCodeSent(t *testing.T, w *world) {
	t.Helper()
	if w.sendCount != 1 || w.sentCode != w.code || w.sentTo != testEmail {
		t.Fatalf("expected one email with the generated code to %s, got sends=%d to=%q code=%q", testEmail, w.sendCount, w.sentTo, w.sentCode)
	}
	if w.upserted.CodeHash == w.code {
		t.Fatal("the plain code was stored")
	}
	if w.upserted.CodeHash != (fakeCodes{w}).Hash(userID, w.code) {
		t.Fatalf("expected the stored hash of the sent code, got %q", w.upserted.CodeHash)
	}
}
