package application

import (
	"context"
	"errors"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/auth/port/out"
)

type authService struct {
	users         out.UserFinder
	verifier      out.PasswordVerifier
	dummyHash     string
	sessions      out.SessionRepository
	sessionTokens out.SessionTokens
	now           func() time.Time
}

// NewAuthService construye el puerto de entrada in.AuthService. Depende
// solo de puertos de salida: ni config ni bcrypt ni GORM aparecen aquí.
//
// dummyHash es un hash válido para verifier, con el mismo costo que los
// reales, contra el que se compara cuando el usuario no existe.
func NewAuthService(
	users out.UserFinder,
	verifier out.PasswordVerifier,
	dummyHash string,
	sessions out.SessionRepository,
	sessionTokens out.SessionTokens,
) in.AuthService {
	return &authService{
		users: users, verifier: verifier, dummyHash: dummyHash,
		sessions: sessions, sessionTokens: sessionTokens, now: time.Now,
	}
}

// Login comprueba las credenciales y abre una sesión. Ningún rechazo llega
// a tocar las sesiones.
func (s *authService) Login(ctx context.Context, cmd in.LoginCommand) (string, error) {
	creds, err := s.users.FindByEmail(ctx, cmd.Email)
	if errors.Is(err, domain.ErrUserNotFound) {
		// Email desconocido y password incorrecta hacen el mismo trabajo y
		// devuelven el mismo error: defensa contra enumeración de usuarios.
		// El resultado se descarta: sin usuario nunca hay login.
		s.verifier.Matches(cmd.Password, s.dummyHash)
		return "", domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if !s.verifier.Matches(cmd.Password, creds.PasswordHash) {
		return "", domain.ErrInvalidCredentials
	}
	if !creds.Active {
		return "", domain.ErrUserInactive
	}
	// Va después de la contraseña a propósito (SPEC 02, C8): con una
	// contraseña incorrecta la respuesta sigue siendo el 401 genérico.
	if !creds.EmailVerified {
		return "", domain.ErrEmailNotVerified
	}

	return s.openSession(ctx, creds.UserID)
}
