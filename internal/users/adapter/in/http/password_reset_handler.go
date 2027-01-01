package http

import (
	nethttp "net/http"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/users/port/in"

	"github.com/gin-gonic/gin"
)

// RequestPasswordResetRequest es el cuerpo para pedir el código que permite
// recuperar la contraseña. El formato del correo lo valida el dominio
// (SPEC 06).
type RequestPasswordResetRequest struct {
	Email string `json:"email" binding:"required"`
}

// ResetPasswordRequest es el cuerpo para poner la contraseña nueva. La
// política de la contraseña la valida el dominio.
type ResetPasswordRequest struct {
	Email       string `json:"email" binding:"required"`
	Code        string `json:"code" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

const (
	// resetAcceptedMessage es la única respuesta de un pedido válido, tenga
	// o no un usuario el correo (A5).
	resetAcceptedMessage = "Si el correo tiene un usuario, te enviamos un código para cambiar la contraseña."
	resetDoneMessage     = "Contraseña actualizada. Ya puedes entrar con la nueva."
)

// RequestPasswordReset envía el código de recuperación. Es público.
func (h *UserHandler) RequestPasswordReset(c *gin.Context) {
	var req RequestPasswordResetRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.userService.RequestPasswordReset(c.Request.Context(), in.RequestPasswordResetCommand{
		Email: req.Email, ClientIP: c.ClientIP(),
	})
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusAccepted, gin.H{"message": resetAcceptedMessage})
}

// ResetPassword cambia la contraseña con el código recibido por correo. Es
// público y no abre una sesión.
func (h *UserHandler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.userService.ResetPassword(c.Request.Context(), in.ResetPasswordCommand{
		Email: req.Email, Code: req.Code, NewPassword: req.NewPassword, ClientIP: c.ClientIP(),
	})
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusOK, gin.H{"message": resetDoneMessage})
}
