// Package apidocs contiene el catálogo de la API en formato OpenAPI y la
// página /docs que lo muestra con Swagger UI (SPEC 08). No es un módulo de
// negocio: no tiene dominio ni casos de uso.
package apidocs

import (
	"bytes"
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed openapi.yaml
var spec []byte

//go:embed index.html
var indexHTML []byte

//go:embed init.js
var initJS []byte

// swaggerUICDN es la única ruta del CDN de la que la CSP admite archivos.
// index.html repite la versión; una prueba impide que queden distintas.
const swaggerUICDN = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/"

// contentSecurityPolicy limita la página: solo los scripts propios y los de
// esa versión de Swagger UI, conexiones solo a esta API y sin marcos.
const contentSecurityPolicy = "default-src 'none'; " +
	"script-src 'self' " + swaggerUICDN + "; " +
	"style-src " + swaggerUICDN + "; " +
	"img-src 'self' data:; " +
	"connect-src 'self'; " +
	"base-uri 'none'; " +
	"form-action 'none'; " +
	"frame-ancestors 'none'"

// Spec devuelve una copia del catálogo, tal como está en openapi.yaml.
func Spec() []byte {
	return bytes.Clone(spec)
}

// RegisterRoutes publica la página y el catálogo en /docs. Son rutas públicas
// y no hacen parte de la API: quien llama decide si se registran.
func RegisterRoutes(router *gin.Engine) {
	router.GET("/docs", serve("text/html; charset=utf-8", indexHTML))
	router.GET("/docs/init.js", serve("text/javascript; charset=utf-8", initJS))
	router.GET("/docs/openapi.yaml", serve("application/yaml", spec))
}

// serve responde un archivo embebido con las cabeceras de seguridad.
func serve(contentType string, body []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Content-Security-Policy", contentSecurityPolicy)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, contentType, body)
	}
}
