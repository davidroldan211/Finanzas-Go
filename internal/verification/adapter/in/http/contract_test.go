package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/apidocs/apidocstest"
	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// contractService devuelve en cada caso de uso el error que pida el caso.
type contractService struct {
	in.VerificationService
	err error
}

func (s contractService) Confirm(context.Context, in.ConfirmCommand) error { return s.err }
func (s contractService) Resend(context.Context, in.ResendCommand) error   { return s.err }

// Cada código documentado de las rutas de verification, con las rutas y el
// handler reales (SPEC 08).
func TestContract_Verification(t *testing.T) {
	suite := apidocstest.NewSuite(t, "verification")

	const (
		confirm     = "/api/v1/verification/confirm"
		resend      = "/api/v1/verification/resend"
		confirmBody = `{"email":"ana@ejemplo.co","code":"123456"}`
		resendBody  = `{"email":"ana@ejemplo.co"}`
	)
	failure := errors.New("falla de infraestructura")
	limit := &attempts.LimitError{RetryAfter: time.Minute}

	cases := []struct {
		name   string
		path   string
		body   string
		err    error
		status int
		want   string // fragmento que confirma por qué rama respondió
	}{
		{"confirm", confirm, confirmBody, nil, http.StatusOK, `"message"`},
		{"confirm sin JSON", confirm, "{", nil, http.StatusBadRequest, `"bad_request"`},
		{"confirm con código inválido", confirm, confirmBody, domain.ErrInvalidCode, http.StatusBadRequest, `"invalid_code"`},
		{"confirm sin campos", confirm, `{}`, nil, http.StatusUnprocessableEntity, `"fields"`},
		{"confirm con tope", confirm, confirmBody, limit, http.StatusTooManyRequests, `"rate_limited"`},
		{"confirm con falla", confirm, confirmBody, failure, http.StatusInternalServerError, `"internal_error"`},
		{"resend", resend, resendBody, nil, http.StatusAccepted, `"message"`},
		{"resend sin JSON", resend, "{", nil, http.StatusBadRequest, `"bad_request"`},
		{"resend sin campos", resend, `{}`, nil, http.StatusUnprocessableEntity, `"fields"`},
		{"resend con tope", resend, resendBody, limit, http.StatusTooManyRequests, `"rate_limited"`},
		{"resend con falla", resend, resendBody, failure, http.StatusInternalServerError, `"internal_error"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			SetupVerificationRoutes(router, NewVerificationHandler(contractService{err: tc.err}))

			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := suite.Send(t, router, req)

			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.want)
		})
	}

	suite.CheckComplete(t)
}
