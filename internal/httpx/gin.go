package httpx

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

// AuthGuard es el puerto de entrada que exponen los módulos que protegen
// rutas. Permite que otros módulos registren rutas protegidas sin importar
// el módulo que las autentica.
type AuthGuard func(roles ...string) gin.HandlerFunc

// Claves con las que el AuthGuard deja la identidad verificada en el
// contexto de Gin. Los módulos las leen desde aquí, sin importar auth.
const (
	CtxUserID    = "userID"
	CtxUserRole  = "userRole"
	CtxSessionID = "sessionID"
)

// errorBody es el envelope único de error de la API.
type errorBody struct {
	Error *AppError `json:"error"`
}

// Abort escribe err como AppError JSON y aborta la cadena de Gin.
// Cualquier error no reconocido se convierte en 500 internal_error vía Wrap,
// sin filtrar el mensaje interno al cliente; ese mensaje solo se registra
// en el log del servidor.
func Abort(c *gin.Context, err error) {
	app := Wrap(err)
	if app.Status >= 500 && app.Err != nil {
		// %q escapa los saltos de línea: la ruta y el error pueden traer
		// datos del cliente, que no deben crear líneas de log falsas.
		log.Printf("httpx: %s %q -> %q", c.Request.Method, c.Request.URL.Path, app.Err)
	}
	if app.RetryAfter > 0 {
		c.Header("Retry-After", strconv.FormatInt(ceilDiv(app.RetryAfter, time.Second), 10))
	}
	c.AbortWithStatusJSON(app.Status, errorBody{Error: app})
}

// AbortWith es el atajo para errores construidos in situ en el handler.
func AbortWith(c *gin.Context, app *AppError) {
	Abort(c, app)
}

// El validador de Gin nombra los campos como en el JSON: el cliente tiene que
// reconocer los suyos en el mapa fields de un 422. Va en init porque el
// validador guarda los nombres de cada struct la primera vez que lo ve.
func init() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(jsonFieldName)
	}
}

// jsonFieldName devuelve el nombre del tag json. Vacío significa "sin nombre
// propio", y el validador usa entonces el del struct.
func jsonFieldName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "-" {
		return ""
	}
	return name
}

// BindJSON hace ShouldBindJSON sobre dst y, si falla, aborta la petición con
// la respuesta apropiada: 422 con el mapa de campos si el fallo es de
// validación, o 400 si el cuerpo no es JSON válido. Devuelve false cuando ya
// respondió — el handler debe hacer return en ese caso.
func BindJSON(c *gin.Context, dst any) bool {
	err := c.ShouldBindJSON(dst)
	if err == nil {
		return true
	}

	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		Abort(c, Validation(fieldErrors(ve)))
		return false
	}

	Abort(c, BadRequest("El cuerpo de la solicitud no es JSON válido."))
	return false
}

// fieldErrors traduce validator.ValidationErrors a un mapa campo -> mensaje.
func fieldErrors(ve validator.ValidationErrors) map[string]string {
	fields := make(map[string]string, len(ve))
	for _, fe := range ve {
		fields[fe.Field()] = fmt.Sprintf("no cumple la regla '%s'", fe.Tag())
	}
	return fields
}
