package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/verification/application"
	"finanzas-api/internal/verification/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func init() { gin.SetMode(gin.TestMode) }

// --- Dobles mínimos para usar el servicio real de application ---

type state struct {
	target       *domain.Target
	verification *domain.Verification
	sends        int
	takeErr      error
	subjects     []string
}

type repo struct{ s *state }

func (r repo) FindByUser(ctx context.Context, userID uuid.UUID, purpose string) (*domain.Verification, error) {
	if r.s.verification == nil {
		return nil, domain.ErrVerificationNotFound
	}
	cp := *r.s.verification
	return &cp, nil
}
func (r repo) Upsert(ctx context.Context, v *domain.Verification) error { return nil }
func (r repo) IncrementAttempts(ctx context.Context, id uuid.UUID) (int, error) {
	if r.s.verification.Attempts >= r.s.verification.MaxAttempts {
		return 0, domain.ErrAttemptsExhausted
	}
	r.s.verification.Attempts++
	return r.s.verification.Attempts, nil
}
func (r repo) MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error { return nil }

type lookup struct{ s *state }

func (l lookup) FindByEmail(ctx context.Context, email string) (*domain.Target, error) {
	if l.s.target == nil || l.s.target.Email != email {
		return nil, domain.ErrUserNotFound
	}
	cp := *l.s.target
	return &cp, nil
}

type codes struct{}

func (codes) Generate() (string, error)                     { return "654321", nil }
func (codes) Hash(userID uuid.UUID, code string) string     { return "h:" + userID.String() + ":" + code }
func (c codes) Matches(u uuid.UUID, code, hash string) bool { return c.Hash(u, code) == hash }

type sender struct{ s *state }

func (s sender) SendVerificationCode(ctx context.Context, to, code string) error {
	s.s.sends++
	return nil
}
func (s sender) SendPasswordResetCode(ctx context.Context, to, code string) error {
	return s.SendVerificationCode(ctx, to, code)
}

type confirmer struct{}

func (confirmer) MarkEmailVerified(ctx context.Context, userID uuid.UUID) error { return nil }

type limiter struct{ s *state }

func (l limiter) Take(ctx context.Context, keys ...attempts.Key) error {
	for _, k := range keys {
		l.s.subjects = append(l.s.subjects, k.Subject)
	}
	return l.s.takeErr
}
func (l limiter) GiveBack(ctx context.Context, keys ...attempts.Key) error { return nil }

const email = "ana@ejemplo.co"

var uid = uuid.MustParse("33333333-3333-3333-3333-333333333333")

// newState deja un usuario sin verificar con el código "123456" vigente,
// creado hace 2 minutos (fuera del cooldown).
func newState() *state {
	s := &state{target: &domain.Target{UserID: uid, Email: email}}
	s.verification = domain.NewVerification(uid, email, domain.PurposeEmailVerification, codes{}.Hash(uid, "123456"), time.Now().Add(-2*time.Minute))
	return s
}

func newHandler(s *state) *VerificationHandler {
	svc := application.NewVerificationService(repo{s}, lookup{s}, codes{}, sender{s}, confirmer{}, limiter{s})
	return NewVerificationHandler(svc)
}

func do(h gin.HandlerFunc, body string) (int, string) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h(c)
	return w.Code, w.Body.String()
}

// --- confirm ---

func TestConfirm_Success_Returns200(t *testing.T) {
	code, body := do(newHandler(newState()).Confirm, `{"email":"ana@ejemplo.co","code":"123456"}`)
	if code != 200 || !strings.Contains(body, confirmedMessage) {
		t.Fatalf("expected 200 with the confirmed message, got %d: %s", code, body)
	}
}

func TestConfirm_AllFailuresHaveTheSameBody(t *testing.T) {
	used := time.Now().Add(-time.Minute)
	cases := []struct {
		name  string
		setup func(s *state)
		body  string
	}{
		{"correo desconocido", func(s *state) {}, `{"email":"otro@ejemplo.co","code":"123456"}`},
		{"ya verificado", func(s *state) { s.target.Verified = true }, `{"email":"ana@ejemplo.co","code":"123456"}`},
		{"código incorrecto", func(s *state) {}, `{"email":"ana@ejemplo.co","code":"000000"}`},
		{"vencido", func(s *state) { s.verification.ExpiresAt = time.Now().Add(-time.Second) }, `{"email":"ana@ejemplo.co","code":"123456"}`},
		{"usado", func(s *state) { s.verification.UsedAt = &used }, `{"email":"ana@ejemplo.co","code":"123456"}`},
		{"agotado", func(s *state) { s.verification.Attempts = domain.MaxAttempts }, `{"email":"ana@ejemplo.co","code":"123456"}`},
		{"formato inválido", func(s *state) {}, `{"email":"ana@ejemplo.co","code":"12ab"}`},
		{"sin código guardado", func(s *state) { s.verification = nil }, `{"email":"ana@ejemplo.co","code":"123456"}`},
	}

	var first string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newState()
			tc.setup(s)
			code, body := do(newHandler(s).Confirm, tc.body)
			if code != 400 {
				t.Fatalf("expected 400, got %d: %s", code, body)
			}
			if !strings.Contains(body, `"code":"invalid_code"`) {
				t.Fatalf("expected invalid_code, got %s", body)
			}
			if first == "" {
				first = body
			} else if body != first {
				t.Fatalf("bodies differ:\nfirst: %s\nthis:  %s", first, body)
			}
		})
	}
}

func TestConfirm_FiveWrongAttemptsThenRightCodeFails(t *testing.T) {
	s := newState()
	h := newHandler(s)
	for i := 0; i < domain.MaxAttempts; i++ {
		if code, _ := do(h.Confirm, `{"email":"ana@ejemplo.co","code":"000000"}`); code != 400 {
			t.Fatalf("attempt %d: expected 400, got %d", i+1, code)
		}
	}
	if code, body := do(h.Confirm, `{"email":"ana@ejemplo.co","code":"123456"}`); code != 400 {
		t.Fatalf("expected 400 for the right code after 5 failures, got %d: %s", code, body)
	}
}

func TestConfirm_MissingField_Returns422(t *testing.T) {
	if code, _ := do(newHandler(newState()).Confirm, `{"email":"ana@ejemplo.co"}`); code != 422 {
		t.Fatalf("expected 422 for a missing code, got %d", code)
	}
}

// --- resend ---

func TestResend_SameResponseForEveryCase_OnlyValidOneSends(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(s *state)
		email     string
		wantSends int
	}{
		{"desconocido", func(s *state) {}, "otro@ejemplo.co", 0},
		{"verificado", func(s *state) { s.target.Verified = true }, email, 0},
		{"en cooldown", func(s *state) {
			cooldown := time.Now().Add(30 * time.Second)
			s.verification.CooldownUntil = &cooldown
		}, email, 0},
		{"válido", func(s *state) {}, email, 1},
	}

	var first string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newState()
			tc.setup(s)
			code, body := do(newHandler(s).Resend, `{"email":"`+tc.email+`"}`)
			if code != 202 {
				t.Fatalf("expected 202, got %d: %s", code, body)
			}
			if first == "" {
				first = body
			} else if body != first {
				t.Fatalf("bodies differ:\nfirst: %s\nthis:  %s", first, body)
			}
			if s.sends != tc.wantSends {
				t.Fatalf("expected %d emails, got %d", tc.wantSends, s.sends)
			}
		})
	}
}

func TestToAppError_InternalErrorIsGeneric500(t *testing.T) {
	app := toAppError(errors.New("pq: connection refused 10.0.0.9"))
	if app.Status != 500 || strings.Contains(app.Message, "10.0.0.9") {
		t.Fatalf("expected a generic 500, got %d %q", app.Status, app.Message)
	}
}

// --- SPEC 05 ---

// El tope responde lo mismo para un correo registrado y uno desconocido, y
// cuenta con la IP de la conexión (httptest usa 192.0.2.1).
func TestRateLimited_SameResponseForKnownAndUnknownEmail(t *testing.T) {
	for name, pick := range map[string]func(h *VerificationHandler) gin.HandlerFunc{
		"confirm": func(h *VerificationHandler) gin.HandlerFunc { return h.Confirm },
		"resend":  func(h *VerificationHandler) gin.HandlerFunc { return h.Resend },
	} {
		var bodies []string
		for _, to := range []string{email, "otro@ejemplo.co"} {
			s := newState()
			s.takeErr = &attempts.LimitError{RetryAfter: 12 * time.Minute}
			code, body := do(pick(newHandler(s)), `{"email":"`+to+`","code":"123456"}`)
			if code != 429 || !strings.Contains(body, `"code":"rate_limited"`) {
				t.Fatalf("%s: expected 429 rate_limited, got %d: %s", name, code, body)
			}
			if s.sends != 0 || !slices.Contains(s.subjects, "192.0.2.1") {
				t.Fatalf("%s: expected nothing sent and the client IP counted, got %+v", name, s)
			}
			bodies = append(bodies, body)
		}
		if bodies[0] != bodies[1] {
			t.Fatalf("%s: bodies differ: %v", name, bodies)
		}
	}
}
