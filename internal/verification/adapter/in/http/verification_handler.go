package http

import (
	"errors"
	nethttp "net/http"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/in"

	"github.com/gin-gonic/gin"
)

// Mensajes fijos (SPEC 02): ninguno dice si el correo existe ni en qué
// estado está.
const (
	confirmedMessage   = "Correo confirmado. Ya puedes entrar."
	invalidCodeMessage = "El código no es válido o ya venció. Pide uno nuevo."
	resendMessage      = "Si el correo tiene una cuenta pendiente de confirmar, te enviamos un código nuevo."
)

type VerificationHandler struct {
	service in.VerificationService
}

func NewVerificationHandler(service in.VerificationService) *VerificationHandler {
	return &VerificationHandler{service: service}
}

// ConfirmRequest es el cuerpo de POST /verification/confirm. El formato del
// código lo valida la aplicación: un código mal formado responde igual que
// uno incorrecto, no 422.
type ConfirmRequest struct {
	Email string `json:"email" binding:"required"`
	Code  string `json:"code" binding:"required"`
}

// ResendRequest es el cuerpo de POST /verification/resend.
type ResendRequest struct {
	Email string `json:"email" binding:"required"`
}

// Confirm responde 200 si el código es válido y 400 invalid_code ante
// cualquier otra falla de negocio, siempre con el mismo cuerpo (C3).
func (h *VerificationHandler) Confirm(c *gin.Context) {
	var req ConfirmRequest
	if !httpx.BindJSON(c, &req) {
		return
	}
	if err := h.service.Confirm(c.Request.Context(), in.ConfirmCommand{
		Email: req.Email, Code: req.Code, ClientIP: c.ClientIP(),
	}); err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusOK, gin.H{"message": confirmedMessage})
}

// Resend responde siempre 202 con el mismo cuerpo, se haya enviado un código
// o no (C6). Solo cambian un tope de intentos (429, igual para cualquier
// correo) y un error interno (500 genérico).
func (h *VerificationHandler) Resend(c *gin.Context) {
	var req ResendRequest
	if !httpx.BindJSON(c, &req) {
		return
	}
	if err := h.service.Resend(c.Request.Context(), in.ResendCommand{
		Email: req.Email, ClientIP: c.ClientIP(),
	}); err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusAccepted, gin.H{"message": resendMessage})
}

func toAppError(err error) *httpx.AppError {
	var limit *attempts.LimitError

	switch {
	case errors.As(err, &limit):
		return httpx.RateLimited(limit.RetryAfter).WithErr(err)
	case errors.Is(err, domain.ErrInvalidCode):
		return httpx.New(nethttp.StatusBadRequest, "invalid_code", invalidCodeMessage).WithErr(err)
	case errors.Is(err, domain.ErrEmailRequired):
		return httpx.Validation(map[string]string{"email": "el email es obligatorio"}).WithErr(err)
	default:
		return httpx.Wrap(err)
	}
}
