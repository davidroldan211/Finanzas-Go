package apidocs_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"finanzas-api/internal/apidocs"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func load(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData(apidocs.Spec())
	require.NoError(t, err)
	return doc
}

func TestSpec_IsValidOpenAPI(t *testing.T) {
	doc := load(t)
	assert.Equal(t, "3.0.3", doc.OpenAPI)
	assert.NoError(t, doc.Validate(context.Background()))
}

func TestSpec_ReturnsACopy(t *testing.T) {
	first := apidocs.Spec()
	first[0] = '#'
	assert.NotEqual(t, first[0], apidocs.Spec()[0])
}

// Un campo sin documentar tiene que romper las pruebas de contrato (C8): por
// eso ningún objeto de respuesta admite propiedades de más.
func TestSpec_ResponseSchemasAreClosed(t *testing.T) {
	doc := load(t)
	visited := 0

	var walk func(where, name string, ref *openapi3.SchemaRef)
	walk = func(where, name string, ref *openapi3.SchemaRef) {
		require.NotNil(t, ref, "%s: sin esquema", where)
		schema := ref.Value
		visited++
		composed := append(append(append(openapi3.SchemaRefs{}, schema.AllOf...), schema.OneOf...), schema.AnyOf...)
		assert.True(t, schema.Type != nil || len(composed) > 0, "%s: sin type admite cualquier cosa", where)

		if schema.Type.Is(openapi3.TypeObject) || len(schema.Properties) > 0 {
			extra := schema.AdditionalProperties
			closed := extra.Has != nil && !*extra.Has && extra.Schema == nil
			isFieldsMap := name == "fields" && extra.Schema != nil && len(schema.Properties) == 0
			assert.True(t, closed || isFieldsMap, "%s: falta additionalProperties: false", where)
		}
		for child, property := range schema.Properties {
			walk(where+"."+child, child, property)
		}
		if schema.Items != nil {
			walk(where+"[]", "", schema.Items)
		}
		if schema.AdditionalProperties.Schema != nil {
			walk(where+".*", "", schema.AdditionalProperties.Schema)
		}
		for _, part := range composed {
			walk(where, name, part)
		}
	}
	walkResponse := func(where string, ref *openapi3.ResponseRef) {
		for mime, content := range ref.Value.Content {
			walk(where+" "+mime, "", content.Schema)
		}
	}

	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			for status, response := range operation.Responses.Map() {
				walkResponse(method+" "+path+" "+status, response)
			}
		}
	}
	for name, response := range doc.Components.Responses {
		walkResponse(name, response)
	}
	assert.Positive(t, visited)
}

func TestSpec_EmailsAreFromTheExampleDomain(t *testing.T) {
	emails := regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+`).FindAllString(string(apidocs.Spec()), -1)
	require.NotEmpty(t, emails)
	for _, email := range emails {
		assert.True(t, strings.HasSuffix(email, "@ejemplo.co"), email)
	}
}

// La sesión es obligatoria por defecto y una operación solo puede quitarla,
// con security vacía. Cuáles la quitan se compara con la API real en
// cmd/finanzas.
func TestSpec_Security(t *testing.T) {
	doc := load(t)
	require.Len(t, doc.Security, 1)
	assert.Contains(t, doc.Security[0], "bearerAuth")

	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.Security != nil {
				assert.Empty(t, *operation.Security, "%s %s: omite security o declárala vacía", method, path)
			}
		}
	}
}

// Las pruebas de contrato reparten las operaciones por tag: una sin tag, o
// con uno que nadie declara, se les escaparía.
func TestSpec_EveryOperationHasOneDeclaredTag(t *testing.T) {
	doc := load(t)
	for path, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			if assert.Len(t, operation.Tags, 1, "%s %s debe tener exactamente un tag", method, path) {
				assert.NotNil(t, doc.Tags.Get(operation.Tags[0]),
					"%s %s: el tag %q no está en la lista tags", method, path, operation.Tags[0])
			}
		}
	}
}

func TestSpec_EveryTagHasAContractSuite(t *testing.T) {
	doc := load(t)
	require.NotEmpty(t, doc.Tags)
	suites := contractSuites(t)
	for _, tag := range doc.Tags {
		assert.True(t, suites[tag.Name],
			"el tag %q no tiene suite de contrato: llama a apidocstest.NewSuite(t, %q) en internal/%s/adapter/in/http/contract_test.go",
			tag.Name, tag.Name, tag.Name)
	}
}

// contractSuites devuelve los tags con los que los contract_test.go de los
// módulos llaman a apidocstest.NewSuite.
func contractSuites(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("../*/adapter/in/http/contract_test.go")
	require.NoError(t, err)

	suites := map[string]bool{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || types.ExprString(call.Fun) != "apidocstest.NewSuite" || len(call.Args) != 2 {
				return true
			}
			if literal, ok := call.Args[1].(*ast.BasicLit); ok {
				tag, err := strconv.Unquote(literal.Value)
				require.NoError(t, err)
				suites[tag] = true
			}
			return true
		})
	}
	return suites
}
