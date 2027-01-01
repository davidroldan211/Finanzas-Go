package application

import (
	"context"
	"errors"
	"log"

	"finanzas-api/internal/shared/attempts"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

// RequestEmailChange inicia un cambio de correo (SPEC 03). No modifica al
// usuario: solo guarda un código para el correo pendiente.
//
// El orden importa: la contraseña se comprueba antes de mirar el correo
// nuevo (C2), y un correo ocupado sigue el mismo camino que uno libre salvo
// por el envío (C4, C5). Quien llama no puede distinguirlos.
//
// Hay dos topes (SPEC 05): uno para la contraseña actual, que solo cuenta
// los fallos, y otro para los pedidos de código, que cuenta todos y se
// aplica antes de consultar si el correo está ocupado.
func (s *userService) RequestEmailChange(ctx context.Context, actor in.Actor, cmd in.RequestEmailChangeCommand) error {
	user, err := s.findSelf(ctx, actor, cmd.UserID)
	if err != nil {
		return err
	}
	byPassword := attempts.PasswordUser.For(user.ID.String())
	if err := s.limiter.Take(ctx, byPassword); err != nil {
		return err
	}
	if !s.passwords.Matches(cmd.CurrentPassword, user.PasswordHash) {
		return domain.ErrInvalidPassword
	}
	s.giveBack(ctx, byPassword)

	newEmail, err := domain.ParseNewEmail(cmd.NewEmail, user.Email)
	if err != nil {
		return err
	}
	err = s.limiter.Take(ctx,
		attempts.CodeRequestAccount.For(user.ID.String()),
		attempts.CodeRequestIP.For(attempts.IPSubject(cmd.ClientIP)))
	if err != nil {
		return err
	}
	taken, err := s.repo.ExistsByEmail(ctx, newEmail)
	if err != nil {
		return err
	}
	return s.emailCodes.Start(ctx, user.ID, newEmail, !taken)
}

// ConfirmEmailChange cambia el correo por el que se guardó con el código,
// nunca por uno que llegue en la petición (C9). Si otro usuario lo ocupó
// entretanto, responde igual que con un código inválido (C6).
//
// Antes de cambiarlo cierra las demás sesiones del usuario y conserva la
// actual (SPEC 04, C7). Si no puede, el correo no cambia: nunca queda un
// correo nuevo con sesiones viejas abiertas. El código ya se gastó, así que
// la persona tiene que pedir otro.
//
// El aviso al correo anterior sale después del cambio; si falla, el cambio
// se mantiene (C10).
func (s *userService) ConfirmEmailChange(ctx context.Context, actor in.Actor, cmd in.ConfirmEmailChangeCommand) error {
	user, err := s.findSelf(ctx, actor, cmd.UserID)
	if err != nil {
		return err
	}
	previousEmail := user.Email

	// Se cuenta antes de validar y se devuelve si el código era correcto.
	byAccount := attempts.CodeConfirmAccount.For(user.ID.String())
	byIP := attempts.CodeConfirmIP.For(attempts.IPSubject(cmd.ClientIP))
	if err := s.limiter.Take(ctx, byAccount, byIP); err != nil {
		return err
	}
	newEmail, err := s.emailCodes.Confirm(ctx, user.ID, cmd.Code)
	if err != nil {
		return err
	}
	s.giveBack(ctx, byAccount, byIP)
	if err := s.sessions.RevokeOthers(ctx, user.ID, actor.SessionID); err != nil {
		return err
	}
	if err := s.repo.ChangeEmail(ctx, user.ID, newEmail, s.now()); err != nil {
		if errors.Is(err, domain.ErrEmailTaken) {
			return domain.ErrInvalidEmailCode
		}
		return err
	}

	if err := s.notifier.SendEmailChangedNotice(ctx, previousEmail); err != nil {
		// Solo el ID: el texto del error podría repetir el correo (C11).
		log.Printf("users: no se pudo avisar del cambio de correo del usuario %s", user.ID)
	}
	return nil
}

// giveBack devuelve un intento correcto. Si falla, la acción sigue: solo
// queda un intento contado de más. En el log va solo el nombre de la regla.
func (s *userService) giveBack(ctx context.Context, keys ...attempts.Key) {
	if err := s.limiter.GiveBack(ctx, keys...); err != nil {
		for _, k := range keys {
			log.Printf("users: no se pudo devolver el intento de la regla %s", k.Rule.Name)
		}
	}
}

// findSelf devuelve al usuario solo si actor es él mismo, sin excepción
// para un admin (C1), y si sigue activo: el token puede estar vigente
// después de una desactivación (C12). En cualquier otro caso responde como
// si no existiera.
func (s *userService) findSelf(ctx context.Context, actor in.Actor, userID uuid.UUID) (*domain.User, error) {
	if !actor.IsSelf(userID) {
		return nil, domain.ErrUserNotFound
	}
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !user.IsValidForAuth() {
		return nil, domain.ErrUserNotFound
	}
	return user, nil
}
