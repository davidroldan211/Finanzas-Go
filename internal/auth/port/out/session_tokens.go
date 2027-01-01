package out

// SessionTokens genera los tokens de sesión y los convierte en el hash que
// se persiste. Lo satisface *security.SessionTokens.
type SessionTokens interface {
	Generate() (string, error)
	Hash(token string) string
}
