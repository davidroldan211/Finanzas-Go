// Package apidocstest comprueba que las respuestas de los handlers cumplan
// el catálogo de internal/apidocs (SPEC 08). Es un paquete normal para que
// las pruebas de varios módulos lo compartan, pero solo lo importan archivos
// _test.go: así kin-openapi no entra al binario de la API.
package apidocstest

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"finanzas-api/internal/apidocs"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// specPath es dónde se corrige lo que señala una falla.
const specPath = "internal/apidocs/openapi.yaml"

// Catalog es un catálogo OpenAPI ya validado.
type Catalog struct {
	doc    *openapi3.T
	router routers.Router
}

// loadSpec lee una sola vez el catálogo embebido.
var loadSpec = sync.OnceValues(func() (*Catalog, error) { return parse(apidocs.Spec()) })

// parse lee un catálogo y lo valida, incluidos sus ejemplos.
func parse(data []byte) (*Catalog, error) {
	doc, err := openapi3.NewLoader().LoadFromData(data)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el catálogo: %w", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("el catálogo no es válido: %w", err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron armar las rutas del catálogo: %w", err)
	}
	return &Catalog{doc: doc, router: router}, nil
}

// Load devuelve el catálogo de la API y falla la prueba si no es válido.
func Load(t testing.TB) *Catalog {
	t.Helper()
	catalog, err := loadSpec()
	if err != nil {
		t.Fatalf("%s: %v", specPath, err)
	}
	return catalog
}

// Operation es una operación del catálogo.
type Operation struct {
	Method string
	Path   string // como en el catálogo: /api/v1/users/{id}
	Public bool   // declara security vacía; las demás heredan la global
}

// Operations lista las operaciones del catálogo, ordenadas por ruta y método.
func (c *Catalog) Operations() []Operation {
	var operations []Operation
	for path, item := range c.doc.Paths.Map() {
		for method, operation := range item.Operations() {
			operations = append(operations, Operation{
				Method: method,
				Path:   path,
				Public: operation.Security != nil && len(*operation.Security) == 0,
			})
		}
	}
	slices.SortFunc(operations, func(a, b Operation) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	return operations
}

// Validate falla la prueba si rec, la respuesta a req, no cumple el
// catálogo. En las respuestas 2xx comprueba también la petición; para
// releer su cuerpo usa req.GetBody.
func Validate(t testing.TB, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	if _, err := Load(t).check(req, rec); err != nil {
		t.Errorf("%v (revisa %s)", err, specPath)
	}
}

// operationCode es un código de respuesta de una operación.
type operationCode struct {
	operation string // método y ruta del catálogo
	code      int
}

// check compara la petición y su respuesta con el catálogo y devuelve qué
// operación y código se comprobaron.
func (c *Catalog) check(req *http.Request, rec *httptest.ResponseRecorder) (operationCode, error) {
	route, params, err := c.router.FindRoute(req)
	if err != nil {
		return operationCode{}, fmt.Errorf("%s %s -> %d: la ruta no está en el catálogo: %w",
			req.Method, req.URL.Path, rec.Code, err)
	}
	checked := operationCode{operation: route.Method + " " + route.Path, code: rec.Code}
	fail := func(format string, args ...any) (operationCode, error) {
		return checked, fmt.Errorf("%s -> %d: "+format, append([]any{checked.operation, checked.code}, args...)...)
	}

	// Se mira el código exacto: ni "default" ni un rango lo dan por documentado.
	documented := route.Operation.Responses.Value(strconv.Itoa(rec.Code))
	if documented == nil {
		return fail("el código no está documentado")
	}

	request := req.Clone(req.Context())
	input := &openapi3filter.RequestValidationInput{
		Request:    request,
		PathParams: params,
		Route:      route,
		Options:    options(),
	}

	if rec.Code >= 200 && rec.Code < 300 {
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return fail("no se pudo releer la petición: %w", err)
			}
			request.Body = body
		} else if req.Body != nil && req.Body != http.NoBody {
			return fail("la petición no define GetBody y su cuerpo ya se leyó")
		}
		if err := openapi3filter.ValidateRequest(req.Context(), input); err != nil {
			return fail("la petición no cumple el catálogo: %w", err)
		}
	}

	body := rec.Body.Bytes()
	if len(documented.Value.Content) == 0 && len(body) > 0 {
		return fail("el catálogo no documenta contenido, pero llegó el cuerpo %q", body)
	}
	err = openapi3filter.ValidateResponse(req.Context(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: input,
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Body:                   io.NopCloser(bytes.NewReader(body)),
		Options:                input.Options,
	})
	if err != nil {
		return fail("la respuesta no cumple el catálogo: %w", err)
	}
	return checked, nil
}

func options() *openapi3filter.Options {
	opts := &openapi3filter.Options{
		IncludeResponseStatus: true,
		// El token no se comprueba aquí: eso lo hace el guard real.
		AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
	}
	// Dice qué campo falla y por qué, sin volcar el esquema entero.
	opts.WithCustomSchemaErrorFunc(func(err *openapi3.SchemaError) string {
		return fmt.Sprintf("campo /%s: %s", strings.Join(err.JSONPointer(), "/"), err.Reason)
	})
	return opts
}
