package application

import (
	"context"

	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

// GetPreferences devuelve las preferencias de un usuario (SPEC 07).
//
// La autorización va antes de buscarlo: un usuario ajeno responde igual que
// uno inexistente, sin llegar a consultarlo (C1).
func (s *userService) GetPreferences(ctx context.Context, actor in.Actor, userID uuid.UUID) (domain.Preferences, error) {
	if userID == uuid.Nil {
		return domain.Preferences{}, domain.ErrInvalidUserID
	}
	if !actor.CanAccess(userID) {
		return domain.Preferences{}, domain.ErrUserNotFound
	}
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return domain.Preferences{}, err
	}
	return domain.Preferences{MainCurrency: user.MainCurrency}, nil
}

// UpdatePreferences cambia las preferencias de un usuario (SPEC 07).
//
// El orden importa:
//   - Quien no puede ver al usuario recibe lo mismo que con uno inexistente,
//     antes de validar la moneda: ni un error de validación le dice nada (C1).
//   - Después solo un admin puede no ser el dueño. Puede ver las preferencias
//     pero no cambiarlas, así que se rechaza sin consultar si el usuario
//     existe (C2).
//   - La moneda se valida antes de escribir: solo se guarda una de la lista
//     (C3).
func (s *userService) UpdatePreferences(ctx context.Context, actor in.Actor, cmd in.UpdatePreferencesCommand) (domain.Preferences, error) {
	if cmd.UserID == uuid.Nil {
		return domain.Preferences{}, domain.ErrInvalidUserID
	}
	if !actor.CanAccess(cmd.UserID) {
		return domain.Preferences{}, domain.ErrUserNotFound
	}
	if !actor.IsSelf(cmd.UserID) {
		return domain.Preferences{}, domain.ErrNotOwner
	}
	currency, err := domain.ParseMainCurrency(cmd.MainCurrency)
	if err != nil {
		return domain.Preferences{}, err
	}
	if err := s.repo.SetMainCurrency(ctx, cmd.UserID, currency); err != nil {
		return domain.Preferences{}, err
	}
	return domain.Preferences{MainCurrency: currency}, nil
}
