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

// RequestPasswordReset envía un código para recuperar la contraseña
// (SPEC 06). No modifica al usuario.
//
// El tope se cuenta antes de buscar al usuario, así que un correo
// desconocido gasta lo mismo que uno registrado. Un correo desconocido, un
// usuario inactivo o eliminado y un pedido dentro de la espera mínima
// terminan en nil, igual que un envío (A5, C2). No registra nada en el log:
// el correo es Confidencial y su presencia delataría que existe (C11).
func (s *userService) RequestPasswordReset(ctx context.Context, cmd in.RequestPasswordResetCommand) error {
	email, err := domain.ParseEmail(cmd.Email)
	if err != nil {
		return err
	}
	err = s.limiter.Take(ctx,
		attempts.CodeRequestAccount.For(attempts.EmailSubject(email)),
		attempts.CodeRequestIP.For(attempts.IPSubject(cmd.ClientIP)))
	if err != nil {
		return err
	}
	user, err := s.repo.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !user.IsValidForAuth() {
		return nil
	}
	err = s.resetCodes.Start(ctx, user.ID, user.Email)
	if errors.Is(err, domain.ErrPasswordResetTooSoon) {
		return nil
	}
	return err
}

// ResetPassword cambia la contraseña de quien muestra el código que llegó a
// su correo (SPEC 06). No abre una sesión.
//
// El orden importa:
//   - Los datos se validan sin mirar al usuario, así que la respuesta a una
//     contraseña débil no depende de si el correo existe (C4).
//   - La parte de la política que compara con el nombre se aplica después de
//     un código correcto (C4), y antes de gastarlo: la persona puede probar
//     otra contraseña con el mismo código.
//   - El código se gasta antes de cambiar nada: nunca sirve dos veces (C5).
//   - Las sesiones se cierran antes del cambio. Si no se puede, la
//     contraseña no cambia (C7).
func (s *userService) ResetPassword(ctx context.Context, cmd in.ResetPasswordCommand) error {
	email, err := validateReset(cmd)
	if err != nil {
		return err
	}
	user, codeID, err := s.checkResetCode(ctx, email, cmd)
	if err != nil {
		return err
	}
	if msg := domain.ValidatePassword(cmd.NewPassword, user.Email, user.FirstName, user.LastName); msg != "" {
		return &domain.ValidationError{Fields: map[string]string{"new_password": msg}}
	}
	hash, err := s.hasher.Hash(cmd.NewPassword)
	if err != nil {
		return err
	}
	if err := s.resetCodes.Spend(ctx, codeID); err != nil {
		return err
	}
	if err := s.replacePassword(ctx, user.ID, hash); err != nil {
		return err
	}
	s.afterPasswordReset(ctx, user, email, cmd.ClientIP)
	return nil
}

// validateReset comprueba lo que se puede sin conocer al usuario, reuniendo
// los campos inválidos en un solo ValidationError. Devuelve el correo
// normalizado. No toca ningún puerto.
func validateReset(cmd in.ResetPasswordCommand) (string, error) {
	fields := map[string]string{}

	email, err := domain.ParseEmail(cmd.Email)
	if err != nil {
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			return "", err
		}
		for k, v := range ve.Fields {
			fields[k] = v
		}
	}

	// Con un correo inválido, email llega vacío.
	if msg := domain.ValidatePassword(cmd.NewPassword, email, "", ""); msg != "" {
		fields["new_password"] = msg
	}

	if len(fields) > 0 {
		return "", &domain.ValidationError{Fields: fields}
	}
	return email, nil
}

// checkResetCode busca al usuario de email y valida el código sin gastarlo.
// El intento se cuenta antes de buscar (SPEC 05), así que un correo
// desconocido gasta lo mismo que uno registrado, y solo se devuelve si el
// código era correcto. Un usuario que no puede entrar responde igual que un
// código incorrecto (C3).
func (s *userService) checkResetCode(ctx context.Context, email string, cmd in.ResetPasswordCommand) (*domain.User, uuid.UUID, error) {
	byAccount := attempts.CodeConfirmAccount.For(attempts.EmailSubject(email))
	byIP := attempts.CodeConfirmIP.For(attempts.IPSubject(cmd.ClientIP))
	if err := s.limiter.Take(ctx, byAccount, byIP); err != nil {
		return nil, uuid.Nil, err
	}
	user, err := s.repo.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		return nil, uuid.Nil, domain.ErrInvalidResetCode
	}
	if err != nil {
		return nil, uuid.Nil, err
	}
	if !user.IsValidForAuth() {
		return nil, uuid.Nil, domain.ErrInvalidResetCode
	}
	codeID, err := s.resetCodes.Check(ctx, user.ID, email, cmd.Code)
	if err != nil {
		return nil, uuid.Nil, err
	}
	s.giveBack(ctx, byAccount, byIP)
	return user, codeID, nil
}

// replacePassword cierra las sesiones y guarda la contraseña nueva. Un
// usuario desactivado o eliminado entretanto responde como un código
// inválido (C3).
func (s *userService) replacePassword(ctx context.Context, userID uuid.UUID, hash string) error {
	if err := s.sessions.RevokeAll(ctx, userID); err != nil {
		return err
	}
	err := s.repo.SetPassword(ctx, userID, hash, s.now())
	if errors.Is(err, domain.ErrUserNotFound) {
		return domain.ErrInvalidResetCode
	}
	return err
}

// afterPasswordReset hace lo que sigue a un cambio ya guardado. Nada de
// esto puede deshacerlo, así que cada falla se registra y se sigue con lo
// demás. En el log va solo el ID o el nombre de la regla: el texto del
// error podría repetir datos personales (C11).
//
// Las sesiones se cierran otra vez por si alguien entró con la contraseña
// anterior entre el primer cierre y el cambio. Se reinician los topes de
// login de ese correo, con las mismas claves que usa auth; el tope por IP
// sigue (C10).
//
// Nada de esto se cancela si el cliente se desconecta: la contraseña ya
// cambió, y el segundo cierre de sesiones tiene que ocurrir. Por eso se usa
// ctx sin su cancelación, conservando sus valores.
func (s *userService) afterPasswordReset(ctx context.Context, user *domain.User, email, clientIP string) {
	ctx = context.WithoutCancel(ctx)

	if err := s.sessions.RevokeAll(ctx, user.ID); err != nil {
		log.Printf("users: no se pudieron cerrar otra vez las sesiones del usuario %s", user.ID)
	}

	subject := attempts.EmailSubject(email)
	for _, key := range []attempts.Key{
		attempts.LoginEmail.For(subject),
		attempts.LoginEmailIP.For(subject, attempts.IPSubject(clientIP)),
	} {
		if err := s.limiter.Reset(ctx, key); err != nil {
			log.Printf("users: no se pudo reiniciar la regla %s", key.Rule.Name)
		}
	}

	if err := s.resetNotifier.SendPasswordChangedNotice(ctx, user.Email); err != nil {
		log.Printf("users: no se pudo avisar del cambio de contraseña del usuario %s", user.ID)
	}
}
