package postgres

import (
	"context"
	"fmt"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/out"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// sessionModel es la fila de sessions, la única tabla que auth escribe.
type sessionModel struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	TokenHash  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
}

func (sessionModel) TableName() string { return "sessions" }

// sessionWithOwner agrega a la sesión el estado actual de su dueño. Session
// tiene nombre y tag a propósito: GORM ignora en silencio un struct
// embebido no exportado.
type sessionWithOwner struct {
	Session     sessionModel `gorm:"embedded"`
	OwnerRole   string
	OwnerActive bool
}

func (m *sessionModel) toDomain() *domain.Session {
	return &domain.Session{
		ID:         m.ID,
		UserID:     m.UserID,
		TokenHash:  m.TokenHash,
		CreatedAt:  m.CreatedAt,
		LastUsedAt: m.LastUsedAt,
		ExpiresAt:  m.ExpiresAt,
	}
}

type sessionRepository struct {
	db *gorm.DB
}

// NewSessionRepository implementa out.SessionRepository. Escribe solo en
// sessions; de users lee el rol y el estado, sin importar ese módulo.
func NewSessionRepository(db *gorm.DB) out.SessionRepository {
	return &sessionRepository{db: db}
}

func (r *sessionRepository) Create(ctx context.Context, s *domain.Session) error {
	m := &sessionModel{
		ID:         uuid.New(),
		UserID:     s.UserID,
		TokenHash:  s.TokenHash,
		CreatedAt:  s.CreatedAt,
		LastUsedAt: s.LastUsedAt,
		ExpiresAt:  s.ExpiresAt,
	}
	if err := r.db.WithContext(ctx).Create(m).Error; err != nil {
		return fmt.Errorf("auth: create session: %w", err)
	}
	s.ID = m.ID
	return nil
}

func (r *sessionRepository) FindByTokenHash(ctx context.Context, hash string) (*domain.Session, domain.SessionOwner, error) {
	var m sessionWithOwner
	// Limit y Find en vez de Take: un token desconocido no es un error para
	// GORM y no deja una línea en el log por cada petición.
	res := r.db.WithContext(ctx).
		Table("sessions").
		Select("sessions.*, users.role AS owner_role, (users.is_active AND users.deleted_at IS NULL) AS owner_active").
		Joins("JOIN users ON users.id = sessions.user_id").
		Where("sessions.token_hash = ?", hash).
		Limit(1).Find(&m)
	if res.Error != nil {
		return nil, domain.SessionOwner{}, fmt.Errorf("auth: find session: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, domain.SessionOwner{}, domain.ErrSessionNotFound
	}
	return m.Session.toDomain(), domain.SessionOwner{Role: m.OwnerRole, Active: m.OwnerActive}, nil
}

func (r *sessionRepository) Touch(ctx context.Context, id uuid.UUID, at time.Time) error {
	err := r.db.WithContext(ctx).Model(&sessionModel{}).
		Where("id = ?", id).
		Update("last_used_at", at).Error
	if err != nil {
		return fmt.Errorf("auth: touch session: %w", err)
	}
	return nil
}

func (r *sessionRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.delete(ctx, "id = ?", id)
}

func (r *sessionRepository) DeleteAll(ctx context.Context, userID uuid.UUID) error {
	return r.delete(ctx, "user_id = ?", userID)
}

func (r *sessionRepository) DeleteOthers(ctx context.Context, userID, keepID uuid.UUID) error {
	return r.delete(ctx, "user_id = ? AND id <> ?", userID, keepID)
}

// DeleteExpired usa los mismos límites que domain.Session.IsValid.
func (r *sessionRepository) DeleteExpired(ctx context.Context, userID uuid.UUID, now time.Time) error {
	return r.delete(ctx, "user_id = ? AND (expires_at <= ? OR last_used_at <= ?)",
		userID, now, now.Add(-domain.SessionIdleTTL))
}

func (r *sessionRepository) delete(ctx context.Context, where string, args ...any) error {
	if err := r.db.WithContext(ctx).Where(where, args...).Delete(&sessionModel{}).Error; err != nil {
		return fmt.Errorf("auth: delete sessions: %w", err)
	}
	return nil
}
