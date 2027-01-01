package postgres

import (
	"time"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userModel representa la estructura de persistencia para Gorm. No es la
// entidad de dominio: solo los mappers de este archivo cruzan la frontera.
type userModel struct {
	ID        uuid.UUID `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	Email     string    `gorm:"uniqueIndex;not null"`
	Password  string    `gorm:"not null"`
	FirstName string    `gorm:"not null"`
	LastName  string    `gorm:"not null"`
	Role      string    `gorm:"default:'user'"`
	IsActive  bool      `gorm:"default:true"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`
	// EmailVerifiedAt mapea users.email_verified_at (migración 00004).
	EmailVerifiedAt *time.Time
	// MainCurrency mapea users.main_currency (migración 00008).
	MainCurrency string
}

func (userModel) TableName() string { return "users" }

func toDomain(m *userModel) *domain.User {
	if m == nil {
		return nil
	}
	var deletedAt *time.Time
	if m.DeletedAt.Valid {
		deletedAt = &m.DeletedAt.Time
	}
	return &domain.User{
		ID:           m.ID,
		Email:        m.Email,
		PasswordHash: m.Password,
		FirstName:    m.FirstName,
		LastName:     m.LastName,
		Role:         m.Role,
		IsActive:     m.IsActive,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
		DeletedAt:    deletedAt,

		EmailVerifiedAt: m.EmailVerifiedAt,
		MainCurrency:    money.Currency(m.MainCurrency),
	}
}

func toModel(u *domain.User) *userModel {
	if u == nil {
		return nil
	}
	m := &userModel{
		ID:        u.ID,
		Email:     u.Email,
		Password:  u.PasswordHash,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Role:      u.Role,
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,

		EmailVerifiedAt: u.EmailVerifiedAt,
		MainCurrency:    string(u.MainCurrency),
	}
	if u.DeletedAt != nil {
		m.DeletedAt = gorm.DeletedAt{Time: *u.DeletedAt, Valid: true}
	}
	return m
}
