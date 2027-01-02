package apidocs_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"finanzas-api/internal/apidocs"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// swaggerCDN es la ruta con la versión exacta que fija la spec. La página y
// la CSP tienen que usar esta misma (C3, C4).
const swaggerCDN = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/"

const wantCSP = "default-src 'none'; script-src 'self' " + swaggerCDN + "; style-src " + swaggerCDN +
	"; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// get pide una ruta a un router que solo tiene /docs.
func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	apidocs.RegisterRoutes(r)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestRegisterRoutes_ServesFilesWithSecurityHeaders(t *testing.T) {
	cases := map[string]string{
		"/docs":              "text/html; charset=utf-8",
		"/docs/init.js":      "text/javascript; charset=utf-8",
		"/docs/openapi.yaml": "application/yaml",
	}
	for path, contentType := range cases {
		t.Run(path, func(t *testing.T) {
			rec := get(t, path)

			require.Equal(t, http.StatusOK, rec.Code)
			assert.NotEmpty(t, rec.Body.Bytes())
			assert.Equal(t, contentType, rec.Header().Get("Content-Type"))
			assert.Equal(t, wantCSP, rec.Header().Get("Content-Security-Policy"))
			assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
			assert.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		})
	}
}

func TestRegisterRoutes_ServesTheCatalog(t *testing.T) {
	assert.Equal(t, apidocs.Spec(), get(t, "/docs/openapi.yaml").Body.Bytes())
}

func TestCSP_IsNotRelaxed(t *testing.T) {
	csp := get(t, "/docs").Header().Get("Content-Security-Policy")
	require.NotEmpty(t, csp)
	assert.NotContains(t, csp, "unsafe-inline")
	assert.NotContains(t, csp, "unsafe-eval")
	assert.NotContains(t, csp, "*")
}

// element es una etiqueta de la página con sus atributos y su texto.
type element struct {
	name  string
	attrs map[string]string
	text  string
}

func pageElements(t *testing.T) []element {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(get(t, "/docs").Body.Bytes()))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity

	var elements []element
	inScript := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return elements
		}
		require.NoError(t, err)
		switch node := token.(type) {
		case xml.StartElement:
			found := element{name: strings.ToLower(node.Name.Local), attrs: map[string]string{}}
			for _, attr := range node.Attr {
				found.attrs[strings.ToLower(attr.Name.Local)] = attr.Value
			}
			elements = append(elements, found)
			inScript = found.name == "script"
		case xml.CharData:
			if inScript {
				elements[len(elements)-1].text += string(node)
			}
		case xml.EndElement:
			inScript = false
		}
	}
}

func TestPage_ExternalFilesArePinnedWithIntegrity(t *testing.T) {
	external := map[string]string{}
	for _, el := range pageElements(t) {
		for _, attr := range []string{"src", "href"} {
			url, ok := el.attrs[attr]
			// Lo propio empieza por una sola barra; "//host" es externo.
			if !ok || (strings.HasPrefix(url, "/") && !strings.HasPrefix(url, "//")) {
				continue
			}
			assert.True(t, strings.HasPrefix(url, swaggerCDN), "%s: fuera de %s", url, swaggerCDN)
			assert.Equal(t, "anonymous", el.attrs["crossorigin"], url)
			external[url] = el.attrs["integrity"]
		}
	}

	// Hashes publicados en el paquete de npm.
	assert.Equal(t, map[string]string{
		swaggerCDN + "swagger-ui.css":       "sha384-z/AtSaOHGn5MJ5auAHXUypohywlIWLBZo1jeGmhdpVIbCnFhxAH92cwdV41oyINc",
		swaggerCDN + "swagger-ui-bundle.js": "sha384-fUpRgC19yPykTqzdrUbdAg8NTiu16NEKf9U12J+IJWCg8/1mEI8f2+PEIz60Wyd+",
	}, external)
}

// La CSP bloquea lo que va en línea: la página no puede depender de ello.
func TestPage_HasNothingInline(t *testing.T) {
	scripts := 0
	for _, el := range pageElements(t) {
		assert.NotEqual(t, "style", el.name, "estilo en línea")
		if el.name == "script" {
			scripts++
			assert.NotEmpty(t, el.attrs["src"], "script en línea")
			assert.Empty(t, strings.TrimSpace(el.text), "script en línea")
		}
		for attr := range el.attrs {
			assert.NotEqual(t, "style", attr, "<%s> tiene estilo en línea", el.name)
			assert.False(t, strings.HasPrefix(attr, "on"), "<%s> tiene el atributo %s", el.name, attr)
		}
	}
	assert.Equal(t, 2, scripts)
}

func TestInitJS_KeepsTheTokenAndTheCatalogLocal(t *testing.T) {
	script := get(t, "/docs/init.js").Body.String()

	for _, setting := range []string{"validatorUrl: null", "persistAuthorization: false", "queryConfigEnabled: false"} {
		assert.Contains(t, script, setting)
	}
	assert.NotRegexp(t, regexp.MustCompile("https?:|[\"'`]//"), script, "init.js no usa URLs externas")
}
