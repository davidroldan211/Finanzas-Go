package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureLog devuelve lo que se escriba en el log durante la prueba.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	log.SetOutput(&buffer)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buffer
}

func getPath(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// Apagada, /docs es tan inexistente como cualquier otra ruta (C1).
func TestRegisterDocs_Disabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logged := captureLog(t)
	r := gin.New()
	registerRoutes(r, routeDeps{})

	registerDocs(r, false, "localhost:8080")

	missing := getPath(r, "/no-existe")
	require.Equal(t, http.StatusNotFound, missing.Code)
	for _, path := range []string{"/docs", "/docs/", "/docs/init.js", "/docs/openapi.yaml"} {
		rec := getPath(r, path)
		assert.Equal(t, missing.Code, rec.Code, path)
		assert.Equal(t, missing.Body.String(), rec.Body.String(), path)
		assert.Equal(t, missing.Header(), rec.Header(), path)
	}
	assert.Empty(t, logged.String())
}

// Encendida, agrega solo las tres rutas de /docs: las de la API, que compara
// TestRegisterRoutes con el catálogo, quedan igual.
func TestRegisterDocs_Enabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logged := captureLog(t)
	r := gin.New()
	registerRoutes(r, routeDeps{})
	before := routeNames(r)

	registerDocs(r, true, "localhost:8080")

	assert.ElementsMatch(t,
		append(before, "GET /docs", "GET /docs/init.js", "GET /docs/openapi.yaml"),
		routeNames(r))
	for _, path := range []string{"/docs", "/docs/init.js", "/docs/openapi.yaml"} {
		assert.Equal(t, http.StatusOK, getPath(r, path).Code, path)
	}
	assert.Contains(t, logged.String(), "http://localhost:8080/docs")
}

func routeNames(r *gin.Engine) []string {
	var names []string
	for _, route := range r.Routes() {
		names = append(names, route.Method+" "+route.Path)
	}
	return names
}
