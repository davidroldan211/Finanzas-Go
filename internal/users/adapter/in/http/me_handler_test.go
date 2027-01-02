package http

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"finanzas-api/internal/users/domain"

	"github.com/google/uuid"
)

// Pruebas de GET /users/me (SPEC 09), con los dobles de las de preferencias.

const mePath = "/api/v1/users/me"

func TestGetMe_SameResponseAsByID(t *testing.T) {
	for id, role := range map[string]string{prefSelfID: domain.RoleUser, prefAdminID: domain.RoleAdmin} {
		t.Run(role, func(t *testing.T) {
			p := newPrefPorts()
			byID := p.do(http.MethodGet, userPath(id), "", id, role)
			me := p.do(http.MethodGet, mePath, "", id, role)

			if me.Code != 200 || !strings.Contains(me.Body.String(), `"id":"`+id+`"`) {
				t.Fatalf("expected 200 with the session user, got %d: %s", me.Code, me.Body)
			}
			assertSameResponse(t, byID, me)
			if !slices.Equal(p.roles, []string{domain.RoleUser, domain.RoleAdmin}) {
				t.Fatalf("expected the guard with roles user and admin, got %v", p.roles)
			}
		})
	}
}

// C1: ni a un admin, que sí puede leer a otros, le cambia el resultado un id
// en la petición.
func TestGetMe_IgnoresIDsFromTheRequest(t *testing.T) {
	for id, role := range map[string]string{prefSelfID: domain.RoleUser, prefAdminID: domain.RoleAdmin} {
		t.Run(role, func(t *testing.T) {
			p := newPrefPorts()
			w := p.do(http.MethodGet, mePath+"?id="+prefOtherID, `{"id":"`+prefOtherID+`"}`, id, role)

			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, `"id":"`+id+`"`) || strings.Contains(body, prefOtherID) {
				t.Fatalf("expected only the session user, got %d: %s", w.Code, body)
			}
		})
	}
}

// C3
func TestGetMe_WithoutIdentity_DoesNotReadTheRepository(t *testing.T) {
	p := newPrefPorts()
	w := p.do(http.MethodGet, mePath, "", "", "")

	assertResponse(t, w, 401, `{"error":{"code":"unauthorized","message":"No autorizado."}}`)
	if p.reads != 0 {
		t.Fatalf("expected no repository reads, got %d", p.reads)
	}
}

// C4
func TestGetMe_ExposesOnlyTheProfile(t *testing.T) {
	const storedHash = "valor-que-no-debe-salir"
	p := newPrefPorts()
	p.users[uuid.MustParse(prefSelfID)].PasswordHash = storedHash

	w := p.asSelf(http.MethodGet, mePath, "")

	body := w.Body.String()
	for _, forbidden := range []string{"password", storedHash, "main_currency"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response includes %q: %s", forbidden, body)
		}
	}
	var resp struct {
		User map[string]any `json:"user"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	want := []string{"created_at", "email", "first_name", "full_name", "id", "is_active", "last_name", "role", "updated_at"}
	if got := slices.Sorted(maps.Keys(resp.User)); !slices.Equal(got, want) {
		t.Fatalf("expected keys %v, got %v", want, got)
	}
}

// El usuario se elimina después de que el guard validó su sesión.
func TestGetMe_DeletedUser_Returns404(t *testing.T) {
	p := newPrefPorts()
	delete(p.users, uuid.MustParse(prefSelfID))

	assertResponse(t, p.asSelf(http.MethodGet, mePath, ""), 404,
		`{"error":{"code":"not_found","message":"Usuario no encontrado."}}`)
}

// La ruta fija no cambia las que reciben un id: me no es un UUID.
func TestMePath_OtherMethodsStillRejectIt(t *testing.T) {
	p := newPrefPorts()
	before := p.asAdmin(http.MethodGet, userPath(prefSelfID), "")

	for method, body := range map[string]string{http.MethodPut: `{"first_name":"Otra"}`, http.MethodDelete: ""} {
		assertResponse(t, p.asAdmin(method, mePath, body), 400,
			`{"error":{"code":"bad_request","message":"ID de usuario inválido."}}`)
	}

	after := p.asAdmin(http.MethodGet, userPath(prefSelfID), "")
	if after.Code != 200 || !strings.Contains(after.Body.String(), `"id":"`+prefSelfID+`"`) {
		t.Fatalf("expected 200 with the user, got %d: %s", after.Code, after.Body)
	}
	assertSameResponse(t, before, after)
}
