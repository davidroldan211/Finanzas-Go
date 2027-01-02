package apidocstest

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
)

// errNoOperations indica que un tag no tiene ninguna operación.
var errNoOperations = errors.New("el catálogo no tiene operaciones con ese tag")

// Suite reúne los casos de contrato de las operaciones de un tag y comprueba
// al final que ningún código documentado se haya quedado sin caso.
type Suite struct {
	catalog *Catalog
	tag     string
	covered map[operationCode]bool
}

// NewSuite prepara la suite de un tag del catálogo de la API.
func NewSuite(t testing.TB, tag string) *Suite {
	t.Helper()
	return newSuite(Load(t), tag)
}

func newSuite(catalog *Catalog, tag string) *Suite {
	return &Suite{catalog: catalog, tag: tag, covered: map[operationCode]bool{}}
}

// Send envía req a handler, valida la respuesta contra el catálogo y la
// devuelve. Solo cuenta como caso la que cumple.
func (s *Suite) Send(t testing.TB, handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	if err := keepBody(req); err != nil {
		t.Fatalf("no se pudo leer la petición: %v", err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	checked, err := s.catalog.check(req, rec)
	if err != nil {
		t.Errorf("%v (revisa %s)", err, specPath)
		return rec
	}
	s.covered[checked] = true
	return rec
}

// keepBody deja el cuerpo disponible para el handler y, después, para
// validar la petición.
func keepBody(req *http.Request) error {
	if req.Body == nil || req.Body == http.NoBody {
		return nil
	}
	data, err := io.ReadAll(req.Body)
	if err != nil {
		return err
	}
	if err := req.Body.Close(); err != nil {
		return err
	}
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	req.Body, err = req.GetBody()
	return err
}

// CheckComplete falla la prueba por cada código documentado, en las
// operaciones del tag, que no tuvo un caso.
func (s *Suite) CheckComplete(t testing.TB) {
	t.Helper()
	missing, err := s.missing()
	if err != nil {
		t.Errorf("tag %q: %v (revisa %s)", s.tag, err, specPath)
	}
	for _, m := range missing {
		t.Errorf("%s -> %d: código documentado sin caso de contrato (revisa %s)", m.operation, m.code, specPath)
	}
}

// missing lista, en orden, los códigos documentados que no tuvieron caso.
func (s *Suite) missing() ([]operationCode, error) {
	var missing []operationCode
	operations := 0
	paths := s.catalog.doc.Paths
	for _, path := range paths.InMatchingOrder() {
		for method, operation := range paths.Value(path).Operations() {
			if !slices.Contains(operation.Tags, s.tag) {
				continue
			}
			operations++
			for status := range operation.Responses.Map() {
				code, err := strconv.Atoi(status)
				if err != nil {
					return nil, fmt.Errorf("%s %s: documenta %q en vez de un código exacto", method, path, status)
				}
				if key := (operationCode{method + " " + path, code}); !s.covered[key] {
					missing = append(missing, key)
				}
			}
		}
	}
	if operations == 0 {
		return nil, errNoOperations
	}
	slices.SortFunc(missing, func(a, b operationCode) int {
		return cmp.Or(cmp.Compare(a.operation, b.operation), cmp.Compare(a.code, b.code))
	})
	return missing, nil
}
