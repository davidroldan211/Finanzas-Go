package apidocstest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sample es un catálogo mínimo para probar la validación.
const sample = `
openapi: 3.0.3
info: {title: Prueba, version: "1"}
servers: [{url: /}]
paths:
  /cosas:
    post:
      tags: [cosas]
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties:
                name: {type: string}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                additionalProperties: false
                required: [id]
                properties:
                  id: {type: string}
        "429":
          description: tope
          headers:
            Retry-After:
              required: true
              schema: {type: integer, minimum: 1}
  /cosas/{id}:
    delete:
      tags: [cosas]
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
      responses:
        "204": {description: eliminada}
`

func sampleCatalog(t *testing.T) *Catalog {
	t.Helper()
	catalog, err := parse([]byte(sample))
	require.NoError(t, err)
	return catalog
}

// reply es un handler que responde siempre lo mismo.
func reply(code int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if body != "" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
}

func newRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

// recorder guarda las fallas en vez de marcar la prueba como fallida.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestLoad(t *testing.T) {
	assert.NotNil(t, Load(t))
}

func TestParse_RejectsAnInvalidExample(t *testing.T) {
	broken := strings.Replace(sample, "type: object\n                additionalProperties: false",
		"type: object\n                example: {otro: 1}\n                additionalProperties: false", 1)
	_, err := parse([]byte(broken))
	require.Error(t, err)
}

func TestCheck(t *testing.T) {
	const ok = `{"name":"a"}`
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		handler http.HandlerFunc
		want    string // vacío si debe pasar
	}{
		{"respuesta correcta", "POST", "/cosas", ok, reply(200, `{"id":"1"}`), ""},
		{"parámetro de ruta", "DELETE", "/cosas/123", "", reply(204, ""), ""},
		{"429 con Retry-After", "POST", "/cosas", ok, reply(429, "", "Retry-After", "60"), ""},
		{"campo de más", "POST", "/cosas", ok, reply(200, `{"id":"1","extra":true}`), `"extra" is unsupported`},
		{"campo de menos", "POST", "/cosas", ok, reply(200, `{}`), `"id" is missing`},
		{"código sin documentar", "POST", "/cosas", ok, reply(418, ""), "no está documentado"},
		{"ruta desconocida", "GET", "/otra", "", reply(200, ""), "no está en el catálogo"},
		{"método desconocido", "GET", "/cosas", "", reply(200, ""), "no está en el catálogo"},
		{"429 sin Retry-After", "POST", "/cosas", ok, reply(429, ""), "Retry-After"},
		{"204 con cuerpo", "DELETE", "/cosas/123", "", reply(204, "sobra"), "no documenta contenido"},
		{"otro Content-Type", "POST", "/cosas", ok, reply(200, `{"id":"1"}`, "Content-Type", "text/plain"), "Content-Type"},
		{"petición que no cumple", "POST", "/cosas", `{}`, reply(200, `{"id":"1"}`), "la petición no cumple"},
	}
	catalog := sampleCatalog(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newRequest(tc.method, tc.path, tc.body)
			require.NoError(t, keepBody(req))
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			// El handler real consume el cuerpo antes de que se valide.
			_, err := io.Copy(io.Discard, req.Body)
			require.NoError(t, err)

			_, err = catalog.check(req, rec)
			if tc.want == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// Solo es pública la operación que declara security vacía.
func TestOperations(t *testing.T) {
	assert.Equal(t, []Operation{
		{Method: "POST", Path: "/cosas"},
		{Method: "DELETE", Path: "/cosas/{id}"},
	}, sampleCatalog(t).Operations())

	open := strings.Replace(sample, "    delete:\n", "    delete:\n      security: []\n", 1)
	catalog, err := parse([]byte(open))
	require.NoError(t, err)
	assert.Equal(t, []Operation{
		{Method: "POST", Path: "/cosas"},
		{Method: "DELETE", Path: "/cosas/{id}", Public: true},
	}, catalog.Operations())
}

// Validate usa el catálogo real y señala el archivo que hay que corregir.
func TestValidate_ReportsOperationCodeAndFile(t *testing.T) {
	req := newRequest("POST", "/api/v1/logout", "")
	rec := httptest.NewRecorder()
	rec.WriteHeader(http.StatusTeapot)
	fake := &recorder{TB: t}

	Validate(fake, req, rec)

	require.Len(t, fake.failures, 1)
	assert.Contains(t, fake.failures[0], "POST /api/v1/logout -> 418")
	assert.Contains(t, fake.failures[0], specPath)
}

func TestSuite_ReportsCodesWithoutCase(t *testing.T) {
	suite := newSuite(sampleCatalog(t), "cosas")
	suite.Send(t, reply(200, `{"id":"1"}`), newRequest("POST", "/cosas", `{"name":"a"}`))
	// Una respuesta que no cumple no cuenta como caso.
	rejected := &recorder{TB: t}
	suite.Send(rejected, reply(204, "sobra"), newRequest("DELETE", "/cosas/1", ""))
	require.Len(t, rejected.failures, 1)

	fake := &recorder{TB: t}
	suite.CheckComplete(fake)

	require.Len(t, fake.failures, 2)
	assert.Contains(t, fake.failures[0], "DELETE /cosas/{id} -> 204")
	assert.Contains(t, fake.failures[1], "POST /cosas -> 429")
}

func TestSuite_UnknownTagFails(t *testing.T) {
	fake := &recorder{TB: t}
	newSuite(sampleCatalog(t), "nada").CheckComplete(fake)
	require.Len(t, fake.failures, 1)
}
