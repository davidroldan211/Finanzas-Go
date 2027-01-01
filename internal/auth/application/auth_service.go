package application

import (
	"context"
	"errors"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/auth/port/out"
)

type authService struct {
	users     out.UserFinder
	verifier  out.PasswordVerifier
	dummyHash string
	tokens    out.TokenProvider
}

// NewAuthService construye el puerto de entrada in.AuthService. Depende
// solo de puertos de salida: ni config ni bcrypt ni el HMAC aparecen aquí.
//
// dummyHash es un hash válido para verifier, con el mismo costo que los
// reales, contra el que se compara cuando el usuario no existe.
func NewAuthService(users out.UserFinder, verifier out.PasswordVerifier, dummyHash string, tokens out.TokenProvider) in.AuthService {
	return &authService{users: users, verifier: verifier, dummyHash: dummyHash, tokens: tokens}
}

func (s *authService) Login(ctx context.Context, cmd in.LoginCommand) (domain.Token, error) {
	creds, err := s.users.FindByEmail(ctx, cmd.Email)
	if errors.Is(err, domain.ErrUserNotFound) {
		// Email desconocido y password incorrecta hacen el mismo trabajo y
		// devuelven el mismo error: defensa contra enumeración de usuarios.
		// El resultado se descarta: sin usuario nunca hay login.
		s.verifier.Matches(cmd.Password, s.dummyHash)
		return domain.Token{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return domain.Token{}, err
	}
	if !s.verifier.Matches(cmd.Password, creds.PasswordHash) {
		return domain.Token{}, domain.ErrInvalidCredentials
	}
	if !creds.Active {
		return domain.Token{}, domain.ErrUserInactive
	}
	// Va después de la contraseña a propósito (SPEC 02, C8): con una
	// contraseña incorrecta la respuesta sigue siendo el 401 genérico.
	if !creds.EmailVerified {
		return domain.Token{}, domain.ErrEmailNotVerified
	}

	return s.tokens.Issue(domain.Claims{Subject: creds.UserID, Role: creds.Role})
}
