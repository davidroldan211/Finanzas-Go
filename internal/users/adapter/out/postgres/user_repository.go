package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/out"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

type userPostgresRepository struct {
	db *gorm.DB
}

// NewUserPostgresRepository implementa out.UserRepository contra Postgres/GORM.
func NewUserPostgresRepository(db *gorm.DB) out.UserRepository {
	return &userPostgresRepository{db: db}
}

func (r *userPostgresRepository) Save(ctx context.Context, user *domain.User) error {
	m := toModel(user)
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	if err := r.db.WithContext(ctx).Create(m).Error; err != nil {
		// Dos registros simultáneos con el mismo correo: el segundo choca
		// con el UNIQUE de users.email. Se traduce al sentinel de dominio
		// para que application lo trate igual que un correo existente.
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		return fmt.Errorf("users: save: %w", err)
	}
	*user = *toDomain(m)
	return nil
}

func (r *userPostgresRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("users: find by id: %w", err)
	}
	return toDomain(&m), nil
}

func (r *userPostgresRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	var m userModel
	if err := r.db.WithContext(ctx).Where("email = ?", email).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("users: find by email: %w", err)
	}
	return toDomain(&m), nil
}

// Update escribe todas las columnas menos email, email_verified_at,
// password y main_currency: si alguien confirmó un cambio de correo después de que se leyó
// este usuario, guardarlo no restaura el correo anterior (SPEC 03, C3), y un
// PUT que lo leyó antes de recuperar la contraseña no restaura la anterior
// (SPEC 06, C8) ni deja sin verificar un correo que se confirmó entre la
// lectura y la escritura. Tampoco un PUT simultáneo a un cambio de
// preferencias restaura la moneda anterior (SPEC 07, C4). Select explícito
// impide además que Save inserte una fila cuando no encuentra a quién
// actualizar.
func (r *userPostgresRepository) Update(ctx context.Context, user *domain.User) error {
	m := toModel(user)
	res := r.db.WithContext(ctx).Select("*").Omit("Email", "EmailVerifiedAt", "Password", "MainCurrency").Save(m)
	if res.Error != nil {
		return fmt.Errorf("users: update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	*user = *toDomain(m)
	return nil
}

// ChangeEmail no lee antes de escribir: el UNIQUE de users.email decide si
// el correo está libre, también frente a un usuario eliminado. GORM agrega
// la condición deleted_at IS NULL y actualiza updated_at.
func (r *userPostgresRepository) ChangeEmail(ctx context.Context, id uuid.UUID, email string, verifiedAt time.Time) error {
	res := r.db.WithContext(ctx).Model(&userModel{}).
		Where("id = ?", id).
		Updates(map[string]any{"email": email, "email_verified_at": verifiedAt})
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return domain.ErrEmailTaken
		}
		return fmt.Errorf("users: change email: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// MarkEmailVerified no filtra por email_verified_at IS NULL: así cero filas
// significa siempre que no hay un usuario vigente. COALESCE conserva una
// fecha anterior. GORM agrega la condición deleted_at IS NULL y actualiza
// updated_at.
func (r *userPostgresRepository) MarkEmailVerified(ctx context.Context, id uuid.UUID, verifiedAt time.Time) error {
	res := r.db.WithContext(ctx).Model(&userModel{}).
		Where("id = ?", id).
		Updates(map[string]any{"email_verified_at": gorm.Expr("COALESCE(email_verified_at, ?)", verifiedAt)})
	if res.Error != nil {
		return fmt.Errorf("users: mark email verified: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// SetPassword escribe en una sola sentencia, así el correo solo queda
// verificado junto con el cambio de contraseña (SPEC 06, C9). COALESCE
// conserva una fecha de verificación anterior. GORM agrega la condición
// deleted_at IS NULL y actualiza updated_at.
func (r *userPostgresRepository) SetPassword(ctx context.Context, id uuid.UUID, hash string, verifiedAt time.Time) error {
	res := r.db.WithContext(ctx).Model(&userModel{}).
		Where("id = ? AND is_active = ?", id, true).
		Updates(map[string]any{
			"password":          hash,
			"email_verified_at": gorm.Expr("COALESCE(email_verified_at, ?)", verifiedAt),
		})
	if res.Error != nil {
		return fmt.Errorf("users: set password: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// SetMainCurrency escribe solo la moneda principal (SPEC 07). GORM agrega la
// condición deleted_at IS NULL y actualiza updated_at.
func (r *userPostgresRepository) SetMainCurrency(ctx context.Context, id uuid.UUID, currency money.Currency) error {
	res := r.db.WithContext(ctx).Model(&userModel{}).
		Where("id = ?", id).
		Updates(map[string]any{"main_currency": string(currency)})
	if res.Error != nil {
		return fmt.Errorf("users: set main currency: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

func (r *userPostgresRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// Desactiva y soft-elimina en una única transacción: hoy estas dos
	// escrituras se hacían por separado y el error de la primera se
	// descartaba en silencio.
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&userModel{}).Where("id = ?", id).Update("is_active", false).Error; err != nil {
			return fmt.Errorf("users: deactivate: %w", err)
		}
		if err := tx.Where("id = ?", id).Delete(&userModel{}).Error; err != nil {
			return fmt.Errorf("users: delete: %w", err)
		}
		return nil
	})
}

func (r *userPostgresRepository) List(ctx context.Context, limit, offset int) ([]*domain.User, error) {
	var models []*userModel
	if err := r.db.WithContext(ctx).Limit(limit).Offset(offset).Find(&models).Error; err != nil {
		return nil, fmt.Errorf("users: list: %w", err)
	}
	users := make([]*domain.User, 0, len(models))
	for _, m := range models {
		users = append(users, toDomain(m))
	}
	return users, nil
}

// ExistsByEmail cuenta también los usuarios eliminados (soft delete): la
// columna email es UNIQUE para todas las filas, así que un correo eliminado
// tampoco puede volver a usarse (SPEC 01). El reuso llega con CAP-05.
func (r *userPostgresRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Unscoped().Model(&userModel{}).
		Where("email = ?", email).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("users: exists by email: %w", err)
	}
	return count > 0, nil
}

// pgUniqueViolation es el SQLSTATE de Postgres para una violación de
// restricción UNIQUE.
const pgUniqueViolation = "23505"

// isUniqueViolation indica si err (o algún error que envuelve) es una
// violación de unicidad de Postgres.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}
