package postgres

import (
	"context"
	"time"

	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/out"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userTargetModel es una proyección read-only de la tabla "users", cuyo
// esquema es fuente de verdad en db/migrations (propiedad del módulo users).
// verification solo lee estas 3 columnas y nunca escribe esta tabla: no
// importa el modelo de persistencia de users para no acoplar los módulos.
type userTargetModel struct {
	ID              uuid.UUID
	Email           string
	EmailVerifiedAt *time.Time
}

func (userTargetModel) TableName() string { return "users" }

func toTarget(m *userTargetModel) *domain.Target {
	if m == nil {
		return nil
	}
	return &domain.Target{
		UserID:   m.ID,
		Email:    m.Email,
		Verified: m.EmailVerifiedAt != nil,
	}
}

type userLookup struct {
	db *gorm.DB
}

// NewUserLookup implementa out.UserLookup contra la tabla users, en solo
// lectura. Excluye a los usuarios eliminados (soft delete).
func NewUserLookup(db *gorm.DB) out.UserLookup {
	return &userLookup{db: db}
}

func (l *userLookup) FindByEmail(ctx context.Context, email string) (*domain.Target, error) {
	var m userTargetModel
	err := l.db.WithContext(ctx).
		Where("email = ? AND deleted_at IS NULL", email).
		First(&m).Error
	if err != nil {
		return nil, translateNotFound(err, domain.ErrUserNotFound, "verification: find user by email")
	}
	return toTarget(&m), nil
}
