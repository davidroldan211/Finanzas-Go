package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"finanzas-api/internal/apidocs/apidocstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// ginParam es un parámetro en una ruta de Gin: :id o *resto.
var ginParam = regexp.MustCompile(`[:*]([^/]+)`)

// Las rutas registradas y las del catálogo son las mismas, y coinciden en
// cuáles exigen sesión (SPEC 08). Un módulo nuevo que se registre en
// registerRoutes queda cubierto sin tocar esta prueba.
func TestRegisterRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Sin base ni red: los constructores de los módulos solo guardan sus
	// dependencias.
	r := gin.New()
	registerRoutes(r, routeDeps{})

	routes := r.Routes()
	require.NotEmpty(t, routes, "registerRoutes no registró ninguna ruta")
	operations := apidocstest.Load(t).Operations()
	require.NotEmpty(t, operations, "el catálogo no tiene operaciones")

	// Por "MÉTODO ruta" del catálogo; el valor dice si es pública.
	documented := map[string]bool{}
	for _, operation := range operations {
		documented[operation.Method+" "+operation.Path] = operation.Public
	}

	registered := map[string]bool{}
	for _, route := range routes {
		if !strings.HasPrefix(route.Path, "/api/v1/") {
			t.Errorf("%s %s: registerRoutes solo registra rutas bajo /api/v1", route.Method, route.Path)
			continue
		}
		name := route.Method + " " + ginParam.ReplaceAllString(route.Path, "{$1}")
		registered[name] = true

		public, ok := documented[name]
		if !ok {
			t.Errorf("%s: falta en el catálogo, agrégala en internal/apidocs/openapi.yaml", name)
			continue
		}
		switch protected := requiresSession(r, route.Method, route.Path); {
		case protected && public:
			t.Errorf("%s: la API exige sesión, pero el catálogo la marca pública (security: [])", name)
		case !protected && !public:
			t.Errorf("%s: la API la deja pública, pero el catálogo dice que exige sesión", name)
		}
	}

	for _, operation := range operations {
		if name := operation.Method + " " + operation.Path; !registered[name] {
			t.Errorf("%s: sobra en el catálogo (internal/apidocs/openapi.yaml), la API no tiene esa ruta", name)
		}
	}
}

// requiresSession pide la ruta sin cabecera Authorization. El guard responde
// 401 antes de tocar el servicio; una ruta pública llega a su handler y
// responde otra cosa. Como no hay dependencias, un handler que llegue a
// usarlas entra en pánico: eso también significa que no pidió sesión.
func requiresSession(h http.Handler, method, path string) (protected bool) {
	defer func() {
		if recover() != nil {
			protected = false
		}
	}()
	target := ginParam.ReplaceAllString(path, "00000000-0000-0000-0000-000000000001")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec.Code == http.StatusUnauthorized
}
