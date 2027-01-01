package application

import (
	"context"
	"errors"
	"log"

	"finanzas-api/internal/auth/domain"

	"github.com/google/uuid"
)

// openSession crea una sesión y devuelve su token en claro; solo su hash
// se guarda (C1). Aprovecha para borrar las sesiones vencidas del usuario:
// no hay un trabajo programado que lo haga.
func (s *authService) openSession(ctx context.Context, userID uuid.UUID) (string, error) {
	now := s.now()
	if err := s.sessions.DeleteExpired(ctx, userID, now); err != nil {
		return "", err
	}
	token, err := s.sessionTokens.Generate()
	if err != nil {
		return "", err
	}
	if err := s.sessions.Create(ctx, domain.NewSession(userID, s.sessionTokens.Hash(token), now)); err != nil {
		return "", err
	}
	return token, nil
}

// Authenticate valida el token de una petición (SPEC 04). Toda razón para
// rechazarlo es domain.ErrInvalidToken, sin decir cuál; una falla de la
// base se devuelve tal cual, para que nadie la confunda con una sesión
// cerrada (C8).
//
// El rol y el estado son los de ahora, no los de cuando el usuario entró
// (C5, C6).
func (s *authService) Authenticate(ctx context.Context, token string) (domain.Identity, error) {
	if token == "" {
		return domain.Identity{}, domain.ErrInvalidToken
	}
	session, owner, err := s.sessions.FindByTokenHash(ctx, s.sessionTokens.Hash(token))
	if errors.Is(err, domain.ErrSessionNotFound) {
		return domain.Identity{}, domain.ErrInvalidToken
	}
	if err != nil {
		return domain.Identity{}, err
	}

	now := s.now()
	if !owner.Active || !session.IsValid(now) {
		return domain.Identity{}, domain.ErrInvalidToken
	}

	if session.NeedsTouch(now) {
		if err := s.sessions.Touch(ctx, session.ID, now); err != nil {
			// La petición sigue: perder un registro de uso solo acorta la
			// sesión. En el log va solo su ID (C10).
			log.Printf("auth: no se pudo registrar el uso de la sesión %s", session.ID)
		}
	}
	return domain.Identity{UserID: session.UserID, SessionID: session.ID, Role: owner.Role}, nil
}

// Logout cierra la sesión con la que llegó la petición.
func (s *authService) Logout(ctx context.Context, actor domain.Identity) error {
	return s.sessions.Delete(ctx, actor.SessionID)
}

// LogoutAll cierra todas las sesiones del usuario, incluida la actual.
func (s *authService) LogoutAll(ctx context.Context, actor domain.Identity) error {
	return s.sessions.DeleteAll(ctx, actor.UserID)
}

func (s *authService) RevokeAll(ctx context.Context, userID uuid.UUID) error {
	return s.sessions.DeleteAll(ctx, userID)
}

func (s *authService) RevokeOthers(ctx context.Context, userID, keepSessionID uuid.UUID) error {
	return s.sessions.DeleteOthers(ctx, userID, keepSessionID)
}
