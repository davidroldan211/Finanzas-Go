package http

import (
	"encoding/json"
	"time"

	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

// CreateUserRequest representa la estructura de la petición para crear
// usuario. El binding solo exige que los campos vengan: el formato del correo
// y la política de contraseñas los valida el dominio, que es la única fuente
// de esas reglas (SPEC 01).
type CreateUserRequest struct {
	Email     string `json:"email" binding:"required"`
	FirstName string `json:"first_name" binding:"required"`
	LastName  string `json:"last_name" binding:"required"`
	Password  string `json:"password" binding:"required"`
}

func (r CreateUserRequest) toCommand(clientIP string) in.CreateUserCommand {
	return in.CreateUserCommand{
		Email:     r.Email,
		FirstName: r.FirstName,
		LastName:  r.LastName,
		Password:  r.Password,
		ClientIP:  clientIP,
	}
}

// UpdateUserRequest representa la estructura de la petición para actualizar
// usuario. Un campo ausente en el JSON queda nil y no se toca.
//
// Email solo existe para detectar que el cliente lo mandó, con cualquier
// valor, y responder 422 en vez de ignorarlo (SPEC 03). Nunca llega al
// comando.
type UpdateUserRequest struct {
	Email     json.RawMessage `json:"email"`
	FirstName *string         `json:"first_name" binding:"omitempty"`
	LastName  *string         `json:"last_name" binding:"omitempty"`
	IsActive  *bool           `json:"is_active" binding:"omitempty"`
	Role      *string         `json:"role" binding:"omitempty,oneof=admin user"`
}

func (r UpdateUserRequest) toCommand(id uuid.UUID) in.UpdateUserCommand {
	return in.UpdateUserCommand{
		ID:        id,
		FirstName: r.FirstName,
		LastName:  r.LastName,
		Role:      r.Role,
		IsActive:  r.IsActive,
	}
}

// UserResponse representa la respuesta de usuario (sin contraseña).
type UserResponse struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Role      string    `json:"role"`
	FullName  string    `json:"full_name"`
	IsActive  bool      `json:"is_active"`
	CreatedAt string    `json:"created_at"`
	UpdatedAt string    `json:"updated_at"`
}

func toUserResponse(user *domain.User) UserResponse {
	return UserResponse{
		ID:        user.ID,
		Email:     user.Email,
		FirstName: user.FirstName,
		LastName:  user.LastName,
		Role:      user.Role,
		FullName:  user.GetFullName(),
		IsActive:  user.IsActive,
		CreatedAt: formatUTC(user.CreatedAt),
		UpdatedAt: formatUTC(user.UpdatedAt),
	}
}

// formatUTC escribe la fecha en UTC, con precisión de segundos. La Z del
// formato es un literal: sin convertir antes, una fecha en la zona local del
// servidor saldría marcada como UTC con la hora equivocada.
func formatUTC(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}
