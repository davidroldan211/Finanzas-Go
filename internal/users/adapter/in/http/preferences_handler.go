package http

import (
	nethttp "net/http"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/gin-gonic/gin"
)

// UpdatePreferencesRequest es el cuerpo para cambiar las preferencias
// (SPEC 07). main_currency no lleva binding:"required": la ausencia la valida
// el dominio, para que el 422 use el nombre main_currency (BindJSON la
// nombraría "maincurrency") y el mismo mensaje que una moneda vacía.
type UpdatePreferencesRequest struct {
	MainCurrency string `json:"main_currency"`
}

// PreferencesResponse son las preferencias de un usuario. Van aparte de
// UserResponse: el perfil no incluye la moneda.
type PreferencesResponse struct {
	MainCurrency string `json:"main_currency"`
}

// GetPreferences devuelve las preferencias de un usuario.
func (h *UserHandler) GetPreferences(c *gin.Context) {
	id, actor, ok := userIDAndActor(c)
	if !ok {
		return
	}

	prefs, err := h.userService.GetPreferences(c.Request.Context(), actor, id)
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	writePreferences(c, prefs)
}

// UpdatePreferences cambia las preferencias del usuario autenticado.
func (h *UserHandler) UpdatePreferences(c *gin.Context) {
	id, actor, ok := userIDAndActor(c)
	if !ok {
		return
	}
	var req UpdatePreferencesRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	prefs, err := h.userService.UpdatePreferences(c.Request.Context(), actor, in.UpdatePreferencesCommand{
		UserID:       id,
		MainCurrency: req.MainCurrency,
	})
	if err != nil {
		httpx.Abort(c, toAppError(err))
		return
	}
	writePreferences(c, prefs)
}

func writePreferences(c *gin.Context, prefs domain.Preferences) {
	c.JSON(nethttp.StatusOK, gin.H{
		"preferences": PreferencesResponse{MainCurrency: string(prefs.MainCurrency)},
	})
}
