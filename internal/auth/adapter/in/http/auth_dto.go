package http

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

type LoginRequest struct {
	Email    trimmedEmail `json:"email" binding:"required,email"`
	Password string       `json:"password" binding:"required"`
}

// trimmedEmail quita los espacios alrededor al leer el JSON, antes de que el
// binding valide el formato: el registro también los acepta (issue #43).
type trimmedEmail string

func (e *trimmedEmail) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*e = trimmedEmail(strings.TrimSpace(raw))
	return nil
}

type LoginResponse struct {
	Token  string    `json:"token"`
	UserID uuid.UUID `json:"user_id"`
}
