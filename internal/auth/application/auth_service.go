package application

import (
	"context"
	"errors"
	"log"
	"time"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/auth/port/in"
	"finanzas-api/internal/auth/port/out"
	"finanzas-api/internal/shared/attempts"
)

type authService struct {
	users         out.UserFinder
	verifier      out.PasswordVerifier
	dummyHash     string
	sessions      out.SessionRepository
	sessionTokens out.SessionTokens
	limiter       out.AttemptLimiter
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
	limiter out.AttemptLimiter,
) in.AuthService {
	return &authService{
		users: users, verifier: verifier, dummyHash: dummyHash,
		sessions: sessions, sessionTokens: sessionTokens, limiter: limiter, now: time.Now,
	}
}

// Login comprueba las credenciales y abre una sesión. Ningún rechazo llega
// a tocar las sesiones.
//
// El intento se cuenta antes de comprobar y se devuelve si la contraseña
// era correcta (SPEC 05): contarlo solo al fallar dejaría pasar una ráfaga
// de peticiones simultáneas. Con el tope alcanzado se rechaza también la
// contraseña correcta; comprobarla le confirmaría a un atacante que acertó.
// Un correo desconocido cuenta igual que uno registrado (C3).
func (s *authService) Login(ctx context.Context, cmd in.LoginCommand) (in.LoginResult, error) {
	email, ip := attempts.EmailSubject(cmd.Email), attempts.IPSubject(cmd.ClientIP)
	byEmailIP, byEmail, byIP := attempts.LoginEmailIP.For(email, ip), attempts.LoginEmail.For(email), attempts.LoginIP.For(ip)
	if err := s.limiter.Take(ctx, byEmailIP, byEmail, byIP); err != nil {
		return in.LoginResult{}, err
	}

	// Se busca el mismo correo que se cuenta, en minúsculas y sin espacios,
	// como lo guarda el registro.
	creds, err := s.users.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		// Email desconocido y password incorrecta hacen el mismo trabajo y
		// devuelven el mismo error: defensa contra enumeración de usuarios.
		// El resultado se descarta: sin usuario nunca hay login.
		s.verifier.Matches(cmd.Password, s.dummyHash)
		return in.LoginResult{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return in.LoginResult{}, err
	}
	if !s.verifier.Matches(cmd.Password, creds.PasswordHash) {
		return in.LoginResult{}, domain.ErrInvalidCredentials
	}
	s.forgive(ctx, byEmailIP, byEmail, byIP)
	if !creds.Active {
		return in.LoginResult{}, domain.ErrUserInactive
	}
	// Va después de la contraseña a propósito (SPEC 02, C8): con una
	// contraseña incorrecta la respuesta sigue siendo el 401 genérico.
	if !creds.EmailVerified {
		return in.LoginResult{}, domain.ErrEmailNotVerified
	}

	token, err := s.openSession(ctx, creds.UserID)
	if err != nil {
		return in.LoginResult{}, err
	}
	return in.LoginResult{Token: token, UserID: creds.UserID}, nil
}

// forgive descuenta el intento de un login con la contraseña correcta. Solo
// el contador de correo e IP vuelve a cero; los otros dos conservan los
// fallos anteriores, para que un ataque en curso desde otros lugares no se
// reinicie cada vez que el dueño entra (SPEC 05, C5).
//
// Si falla, el login sigue: solo queda un intento contado de más.
func (s *authService) forgive(ctx context.Context, byEmailIP, byEmail, byIP attempts.Key) {
	if err := s.limiter.GiveBack(ctx, byEmail, byIP); err != nil {
		log.Printf("auth: no se pudo devolver el intento de las reglas %s y %s", byEmail.Rule.Name, byIP.Rule.Name)
	}
	if err := s.limiter.Reset(ctx, byEmailIP); err != nil {
		log.Printf("auth: no se pudo reiniciar la regla %s", byEmailIP.Rule.Name)
	}
}
