package http

import (
	"context"
	"errors"
	"strings"

	"finanzas-api/internal/auth/domain"
	"finanzas-api/internal/httpx"

	"github.com/gin-gonic/gin"
)

// Authenticator es lo único que el guard necesita de auth: validar un
// token. Lo satisface in.AuthService.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (domain.Identity, error)
}

// Guard es el adaptador de entrada que autentica y autoriza por rol.
// Autenticar/autorizar es el caso de uso de auth: solo cambia el adaptador
// que lo dispara (cabecera HTTP en vez de body de login), por eso vive
// aquí y no en un paquete "middleware" neutral.
type Guard struct {
	auth Authenticator
}

func NewGuard(auth Authenticator) *Guard {
	return &Guard{auth: auth}
}

// Handler satisface httpx.AuthGuard. Consulta la sesión en cada petición
// (SPEC 04): cerrar una sesión, desactivar al usuario o cambiar su rol
// surte efecto en la siguiente.
//
// Todos los 401 son idénticos (C9). Si la base falla responde 500 y no deja
// pasar (C8): un 401 haría que el cliente borre una sesión que aún sirve.
func (g *Guard) Handler(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" {
			httpx.Abort(c, httpx.Unauthorized(""))
			return
		}

		fields := strings.Fields(authHeader)
		if len(fields) > 0 && strings.EqualFold(fields[0], "bearer") {
			if len(fields) < 2 {
				httpx.Abort(c, httpx.Unauthorized(""))
				return
			}
			authHeader = fields[1]
		}

		authHeader = strings.TrimSpace(authHeader)
		identity, err := g.auth.Authenticate(c.Request.Context(), authHeader)
		if errors.Is(err, domain.ErrInvalidToken) {
			httpx.Abort(c, httpx.Unauthorized(""))
			return
		}
		if err != nil {
			httpx.Abort(c, httpx.Wrap(err))
			return
		}

		if len(roles) > 0 {
			allowed := false
			for _, r := range roles {
				if identity.Role == r {
					allowed = true
					break
				}
			}
			if !allowed {
				httpx.Abort(c, httpx.Forbidden(""))
				return
			}
		}

		c.Set(httpx.CtxUserID, identity.UserID.String())
		c.Set(httpx.CtxUserRole, identity.Role)
		c.Set(httpx.CtxSessionID, identity.SessionID.String())
		c.Next()
	}
}
