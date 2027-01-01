package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"finanzas-api/internal/verification/domain"
	"finanzas-api/internal/verification/port/out"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type verificationPostgresRepository struct {
	db *gorm.DB
}

// NewVerificationPostgresRepository implementa out.VerificationRepository
// contra Postgres/GORM, usando verificationModel (no la entidad de
// dominio directamente).
func NewVerificationPostgresRepository(db *gorm.DB) out.VerificationRepository {
	return &verificationPostgresRepository{db: db}
}

func (r *verificationPostgresRepository) FindByUser(ctx context.Context, userID uuid.UUID, purpose string) (*domain.Verification, error) {
	var m verificationModel
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND purpose = ?", userID, purpose).
		First(&m).Error
	if err != nil {
		return nil, translateNotFound(err, domain.ErrVerificationNotFound, "verification: find by user")
	}
	return toDomain(&m), nil
}

// Upsert inserta el código o, si ya hay uno para (user_id, purpose),
// sobrescribe todos sus datos: el código anterior deja de servir. RETURNING
// trae el ID real de la fila, que en el caso de conflicto es el existente.
func (r *verificationPostgresRepository) Upsert(ctx context.Context, v *domain.Verification) error {
	m := toModel(v)
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	err := r.db.WithContext(ctx).
		Clauses(
			clause.OnConflict{
				Columns: []clause.Column{{Name: "user_id"}, {Name: "purpose"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"email", "code_hash", "expires_at", "attempts",
					"max_attempts", "cooldown_until", "used_at",
				}),
			},
			clause.Returning{},
		).
		Create(m).Error
	if err != nil {
		return fmt.Errorf("verification: upsert: %w", err)
	}
	*v = *toDomain(m)
	return nil
}

// IncrementAttempts usa un único UPDATE condicional: dos peticiones
// paralelas no pueden leer el mismo contador y superar max_attempts (C4).
func (r *verificationPostgresRepository) IncrementAttempts(ctx context.Context, id uuid.UUID) (int, error) {
	var attempts []int
	err := r.db.WithContext(ctx).Raw(
		`UPDATE email_verifications
		    SET attempts = attempts + 1
		  WHERE id = ? AND attempts < max_attempts
		RETURNING attempts`, id,
	).Scan(&attempts).Error
	if err != nil {
		return 0, fmt.Errorf("verification: increment attempts: %w", err)
	}
	if len(attempts) == 0 {
		return 0, domain.ErrAttemptsExhausted
	}
	return attempts[0], nil
}

func (r *verificationPostgresRepository) MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	res := r.db.WithContext(ctx).Model(&verificationModel{}).
		Where("id = ? AND used_at IS NULL", id).
		Update("used_at", at)
	if res.Error != nil {
		return fmt.Errorf("verification: mark used: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrCodeAlreadyUsed
	}
	return nil
}

// translateNotFound convierte gorm.ErrRecordNotFound en el sentinel de
// dominio dado y envuelve cualquier otro error con op. application nunca ve
// un error de GORM.
func translateNotFound(err, sentinel error, op string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sentinel
	}
	return fmt.Errorf("%s: %w", op, err)
}
