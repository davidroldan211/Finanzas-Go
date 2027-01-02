package apidocs_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"finanzas-api/internal/apidocs/apidocstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const postmanPath = "../../postman/finanzas-go.postman_collection.json"

// postmanItem es una carpeta (con item) o una petición (con request).
type postmanItem struct {
	Name    string        `json:"name"`
	Item    []postmanItem `json:"item"`
	Request *struct {
		Method string `json:"method"`
		URL    struct {
			Host []string `json:"host"`
			Path []string `json:"path"`
		} `json:"url"`
		Auth *struct {
			Type string `json:"type"`
		} `json:"auth"`
		Body *struct {
			Raw string `json:"raw"`
		} `json:"body"`
	} `json:"request"`
}

// La colección de Postman tiene una petición por cada operación del
// catálogo, ni más ni menos, y coinciden en cuáles son públicas y en los
// campos que envían.
func TestPostmanCollection_MatchesTheCatalog(t *testing.T) {
	raw, err := os.ReadFile(postmanPath)
	require.NoError(t, err)
	var collection postmanItem
	require.NoError(t, json.Unmarshal(raw, &collection))

	documented := map[string]bool{} // "MÉTODO ruta" -> es pública
	for _, operation := range apidocstest.Load(t).Operations() {
		documented[operation.Method+" "+operation.Path] = operation.Public
	}
	require.NotEmpty(t, documented)

	doc := load(t)
	param := regexp.MustCompile(`^:(.+)$`)
	seen := map[string]bool{}
	var walk func(items []postmanItem)
	walk = func(items []postmanItem) {
		for _, item := range items {
			walk(item.Item)
			if item.Request == nil || strings.Join(item.Request.URL.Host, ".") != "{{base_url}}" {
				continue // carpeta, o una ayuda que no es de la API
			}
			path := ""
			for _, segment := range item.Request.URL.Path {
				path += "/" + param.ReplaceAllString(segment, "{$1}")
			}
			name := item.Request.Method + " " + path
			assert.False(t, seen[name], "%s: repetida en %s", name, postmanPath)
			seen[name] = true

			public, ok := documented[name]
			if !assert.True(t, ok, "%s: sobra en %s, no está en el catálogo", name, postmanPath) {
				continue
			}
			noAuth := item.Request.Auth != nil && item.Request.Auth.Type == "noauth"
			assert.Equal(t, public, noAuth, "%s: no coincide si es pública", name)

			sent := map[string]any{}
			if item.Request.Body != nil {
				require.NoError(t, json.Unmarshal([]byte(item.Request.Body.Raw), &sent), name)
			}
			operation := doc.Paths.Value(path).GetOperation(item.Request.Method)
			if operation.RequestBody == nil {
				assert.Empty(t, sent, "%s: no lleva cuerpo", name)
				continue
			}
			schema := operation.RequestBody.Value.Content.Get("application/json").Schema.Value
			for field := range sent {
				assert.Contains(t, schema.Properties, field, "%s: campo que no existe", name)
			}
			for _, field := range schema.Required {
				assert.Contains(t, sent, field, "%s: falta un campo obligatorio", name)
			}
		}
	}
	walk(collection.Item)

	for name := range documented {
		assert.True(t, seen[name], "%s: falta en %s", name, postmanPath)
	}
}

// Solo datos ficticios: el archivo se versiona, y Postman puede exportar los
// valores que alguien usó.
func TestPostmanCollection_HasNoRealData(t *testing.T) {
	raw, err := os.ReadFile(postmanPath)
	require.NoError(t, err)
	for _, email := range regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+`).FindAllString(string(raw), -1) {
		assert.True(t, strings.HasSuffix(email, "@ejemplo.co"), email)
	}

	var collection struct {
		Variable []struct{ Key, Value string } `json:"variable"`
	}
	require.NoError(t, json.Unmarshal(raw, &collection))
	values := map[string]string{}
	for _, variable := range collection.Variable {
		values[variable.Key] = variable.Value
	}
	for _, key := range []string{"token", "code", "user_id", "delete_user_id"} {
		value, ok := values[key]
		assert.True(t, ok, "falta la variable %s", key)
		assert.Empty(t, value, "%s debe quedar vacía en el repositorio", key)
	}
	assert.Equal(t, "una-clave-de-ejemplo", values["password"])
	assert.Equal(t, "otra-clave-de-ejemplo", values["new_password"])
}
