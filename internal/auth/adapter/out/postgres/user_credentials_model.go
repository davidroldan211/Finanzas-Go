package postgres

import (
	"time"

	"github.com/google/uuid"
)

// userCredentialsModel es una proyección read-only de la tabla "users",
// cuyo esquema es fuente de verdad en db/migrations/users.sql (propiedad
// del módulo users). auth solo lee estas 6 columnas y nunca escribe en
// esta tabla: no importa el modelo de persistencia de users para no
// acoplar los dos módulos.
type userCredentialsModel struct {
	ID       uuid.UUID
	Email    string
	Password string
	Role     string
	IsActive bool
	// EmailVerifiedAt es NULL mientras el correo no se confirme (SPEC 02).
	EmailVerifiedAt *time.Time
}

func (userCredentialsModel) TableName() string { return "users" }
