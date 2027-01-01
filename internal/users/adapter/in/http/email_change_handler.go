package http

import (
	nethttp "net/http"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/users/port/in"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// RequestEmailChangeRequest es el cuerpo para pedir un cambio de correo. El
// formato del correo lo valida el dominio (SPEC 03).
type RequestEmailChangeRequest struct {
	NewEmail        string `json:"new_email" binding:"required"`
	CurrentPassword string `json:"current_password" binding:"required"`
}

// ConfirmEmailChangeRequest es el cuerpo para confirmarlo. No tiene correo:
// se usa el que se guardó con el código, y cualquier otro campo se ignora.
type ConfirmEmailChangeRequest struct {
	Code string `json:"code" binding:"required"`
}

const (
	// emailChangeAcceptedMessage es la única respuesta de un pedido válido,
	// esté el correo libre u ocupado (A5).
	emailChangeAcceptedMessage  = "Si el correo está disponible, te enviamos un código para confirmarlo."
	emailChangeConfirmedMessage = "Correo actualizado. Desde ahora entras con el nuevo."
)

// RequestEmailChange inicia el cambio de correo del usuario autenticado.
func (h *UserHandler) RequestEmailChange(c *gin.Context) {
	id, actor, ok := userIDAndActor(c)
	if !ok {
		return
	}
	var req RequestEmailChangeRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.userService.RequestEmailChange(c.Request.Context(), actor, in.RequestEmailChangeCommand{
		UserID:          id,
		NewEmail:        req.NewEmail,
		CurrentPassword: req.CurrentPassword,
		ClientIP:        c.ClientIP(),
	})
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusAccepted, gin.H{"message": emailChangeAcceptedMessage})
}

// ConfirmEmailChange confirma el cambio con el código recibido en el correo
// nuevo.
func (h *UserHandler) ConfirmEmailChange(c *gin.Context) {
	id, actor, ok := userIDAndActor(c)
	if !ok {
		return
	}
	var req ConfirmEmailChangeRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.userService.ConfirmEmailChange(c.Request.Context(), actor, in.ConfirmEmailChangeCommand{
		UserID: id, Code: req.Code, ClientIP: c.ClientIP(),
	})
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	c.JSON(nethttp.StatusOK, gin.H{"message": emailChangeConfirmedMessage})
}

// userIDAndActor lee el :id de la ruta y la identidad del guard. Si falta
// alguno responde 400 o 401 y devuelve false.
func userIDAndActor(c *gin.Context) (uuid.UUID, in.Actor, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.Abort(c, httpx.BadRequest("ID de usuario inválido."))
		return uuid.Nil, in.Actor{}, false
	}
	actor, ok := actorFrom(c)
	if !ok {
		httpx.Abort(c, httpx.Unauthorized(""))
		return uuid.Nil, in.Actor{}, false
	}
	return id, actor, true
}
