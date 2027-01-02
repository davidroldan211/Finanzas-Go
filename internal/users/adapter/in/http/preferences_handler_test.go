package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"finanzas-api/internal/httpx"
	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/application"
	"finanzas-api/internal/users/domain"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Estas pruebas pasan por el router real y el servicio real de application;
// solo los puertos de salida son dobles.

const (
	prefSelfID    = "22222222-2222-2222-2222-222222222222"
	prefOtherID   = "33333333-3333-3333-3333-333333333333"
	prefAdminID   = "44444444-4444-4444-4444-444444444444"
	prefMissingID = "66666666-6666-6666-6666-666666666666"

	prefBodyCOP = `{"preferences":{"main_currency":"COP"}}`
	prefBodyUSD = `{"preferences":{"main_currency":"USD"}}`
)

func userPath(id string) string { return "/api/v1/users/" + id }
func prefPath(id string) string { return userPath(id) + "/preferences" }

// prefPorts es un repositorio con varios usuarios. Lo que no se redefine aquí
// viene de memUserRepository.
type prefPorts struct {
	memUserRepository
	users          map[uuid.UUID]*domain.User
	repoErr        error
	reads          int // llamadas a FindByID
	currencyWrites int
	roles          []string // roles del guard por el que pasó la petición
}

func newPrefPorts() *prefPorts {
	p := &prefPorts{users: map[uuid.UUID]*domain.User{}}
	for id, role := range map[string]string{
		prefSelfID: domain.RoleUser, prefOtherID: domain.RoleUser, prefAdminID: domain.RoleAdmin,
	} {
		uid := uuid.MustParse(id)
		p.users[uid] = &domain.User{
			ID: uid, Email: "persona@ejemplo.co", FirstName: "Ana", LastName: "Pérez",
			Role: role, IsActive: true, MainCurrency: money.COP,
		}
	}
	return p
}

func (p *prefPorts) currency(id string) money.Currency {
	return p.users[uuid.MustParse(id)].MainCurrency
}

func (p *prefPorts) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	p.reads++
	if p.repoErr != nil {
		return nil, p.repoErr
	}
	u, ok := p.users[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	found := *u
	return &found, nil
}

// Update no escribe la moneda, como el repositorio real.
func (p *prefPorts) Update(ctx context.Context, u *domain.User) error {
	stored, ok := p.users[u.ID]
	if !ok {
		return domain.ErrUserNotFound
	}
	stored.FirstName, stored.LastName = u.FirstName, u.LastName
	stored.Role, stored.IsActive = u.Role, u.IsActive
	return nil
}

func (p *prefPorts) List(ctx context.Context, limit, offset int) ([]*domain.User, error) {
	var users []*domain.User
	for _, u := range p.users {
		found := *u
		users = append(users, &found)
	}
	return users, nil
}

func (p *prefPorts) SetMainCurrency(ctx context.Context, id uuid.UUID, currency money.Currency) error {
	if p.repoErr != nil {
		return p.repoErr
	}
	u, ok := p.users[id]
	if !ok {
		return domain.ErrUserNotFound
	}
	p.currencyWrites++
	u.MainCurrency = currency
	return nil
}

// do envía la petición como userID con role; userID vacío simula que el guard
// no dejó identidad.
func (p *prefPorts) do(method, path, body, userID, role string) *httptest.ResponseRecorder {
	svc := application.NewUserService(p, fakeHasher{}, noopStarter{}, nil, nil, nil, nil, nil, nil, noopLimiter{})
	r := gin.New()
	p.roles = nil
	SetupUserRoutes(r, NewUserHandler(svc), func(roles ...string) gin.HandlerFunc {
		return func(c *gin.Context) {
			p.roles = roles
			if userID != "" {
				c.Set(httpx.CtxUserID, userID)
				c.Set(httpx.CtxUserRole, role)
				c.Set(httpx.CtxSessionID, testSessionID)
			}
		}
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func (p *prefPorts) asSelf(method, path, body string) *httptest.ResponseRecorder {
	return p.do(method, path, body, prefSelfID, domain.RoleUser)
}

func (p *prefPorts) asAdmin(method, path, body string) *httptest.ResponseRecorder {
	return p.do(method, path, body, prefAdminID, domain.RoleAdmin)
}

func TestPreferences_OwnerReadsAndChanges(t *testing.T) {
	for _, body := range []string{`{"main_currency":"USD"}`, `{"main_currency":" usd "}`} {
		t.Run(body, func(t *testing.T) {
			p := newPrefPorts()
			assertResponse(t, p.asSelf(http.MethodGet, prefPath(prefSelfID), ""), 200, prefBodyCOP)
			assertResponse(t, p.asSelf(http.MethodPut, prefPath(prefSelfID), body), 200, prefBodyUSD)
			if got := p.currency(prefSelfID); got != money.USD {
				t.Fatalf("expected USD stored, got %q", got)
			}
			assertResponse(t, p.asSelf(http.MethodGet, prefPath(prefSelfID), ""), 200, prefBodyUSD)
		})
	}
}

// C1: un usuario ajeno y uno inexistente responden lo mismo byte a byte,
// también con una moneda inválida.
func TestPreferences_OtherUserLooksLikeMissing(t *testing.T) {
	notFound := `{"error":{"code":"not_found","message":"Usuario no encontrado."}}`
	cases := []struct{ name, method, body string }{
		{"leer", http.MethodGet, ""},
		{"cambiar", http.MethodPut, `{"main_currency":"USD"}`},
		{"cambiar con moneda inválida", http.MethodPut, `{"main_currency":"JPY"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPrefPorts()
			other := p.asSelf(tc.method, prefPath(prefOtherID), tc.body)
			missing := p.asSelf(tc.method, prefPath(prefMissingID), tc.body)

			assertResponse(t, missing, 404, notFound)
			assertSameResponse(t, missing, other)
			if p.currencyWrites != 0 || p.currency(prefOtherID) != money.COP {
				t.Fatal("nothing must change")
			}
		})
	}
}

// C2: un admin lee las preferencias de otro, pero no las cambia.
func TestPreferences_AdminReadsButDoesNotChangeOthers(t *testing.T) {
	p := newPrefPorts()
	assertResponse(t, p.asAdmin(http.MethodGet, prefPath(prefOtherID), ""), 200, prefBodyCOP)

	assertResponse(t, p.asAdmin(http.MethodPut, prefPath(prefOtherID), `{"main_currency":"USD"}`), 403,
		`{"error":{"code":"forbidden","message":"Solo el propio usuario puede cambiar sus preferencias."}}`)
	if p.currencyWrites != 0 || p.currency(prefOtherID) != money.COP {
		t.Fatal("nothing must change")
	}

	assertResponse(t, p.asAdmin(http.MethodPut, prefPath(prefAdminID), `{"main_currency":"USD"}`), 200, prefBodyUSD)
	if p.currency(prefAdminID) != money.USD {
		t.Fatalf("expected the admin's own currency stored, got %q", p.currency(prefAdminID))
	}

	assertResponse(t, p.asAdmin(http.MethodGet, prefPath(prefMissingID), ""), 404,
		`{"error":{"code":"not_found","message":"Usuario no encontrado."}}`)
}

func TestUpdatePreferences_InvalidCurrency_Returns422(t *testing.T) {
	const required, unsupported = "la moneda principal es obligatoria", "moneda no admitida; usa COP, USD o EUR"
	cases := []struct{ body, message string }{
		{`{}`, required},
		{`{"main_currency":""}`, required},
		{`{"main_currency":null}`, required},
		{`{"main_currency":"JPY"}`, unsupported},
		{`{"main_currency":"XYZ"}`, unsupported},
	}
	for _, tc := range cases {
		t.Run(tc.body, func(t *testing.T) {
			p := newPrefPorts()
			w := p.asSelf(http.MethodPut, prefPath(prefSelfID), tc.body)

			assertResponse(t, w, 422, `{"error":{"code":"validation_error","message":"Hay campos inválidos.",`+
				`"fields":{"main_currency":"`+tc.message+`"}}}`)
			if p.currencyWrites != 0 || p.currency(prefSelfID) != money.COP {
				t.Fatal("nothing must change")
			}
		})
	}
}

func TestPreferences_ErrorResponses(t *testing.T) {
	const usd = `{"main_currency":"USD"}`
	self := prefPath(prefSelfID)
	cases := []struct {
		name, method, path, body, userID string
		repoErr                          error
		status                           int
		code                             string
	}{
		{"ID mal formado al leer", http.MethodGet, prefPath("abc"), "", prefSelfID, nil, 400, `"bad_request"`},
		{"ID mal formado al cambiar", http.MethodPut, prefPath("abc"), usd, prefSelfID, nil, 400, `"bad_request"`},
		{"cuerpo que no es JSON", http.MethodPut, self, "no-es-json", prefSelfID, nil, 400, `"bad_request"`},
		{"moneda numérica", http.MethodPut, self, `{"main_currency":840}`, prefSelfID, nil, 400, `"bad_request"`},
		{"sin identidad al leer", http.MethodGet, self, "", "", nil, 401, `"unauthorized"`},
		{"sin identidad al cambiar", http.MethodPut, self, usd, "", nil, 401, `"unauthorized"`},
		{"falla interna al leer", http.MethodGet, self, "", prefSelfID, errors.New("detalle privado"), 500, `"internal_error"`},
		{"falla interna al cambiar", http.MethodPut, self, usd, prefSelfID, errors.New("detalle privado"), 500, `"internal_error"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPrefPorts()
			p.repoErr = tc.repoErr
			w := p.do(tc.method, tc.path, tc.body, tc.userID, domain.RoleUser)

			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) {
				t.Fatalf("expected %d with %s, got %d: %s", tc.status, tc.code, w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), "detalle privado") {
				t.Fatalf("internal error leaked: %s", w.Body)
			}
			if p.currencyWrites != 0 || p.currency(prefSelfID) != money.COP {
				t.Fatal("nothing must change")
			}
		})
	}
}

func TestPreferences_RoutesAreGuardedForUserAndAdmin(t *testing.T) {
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"main_currency":"USD"}`} {
		p := newPrefPorts()
		p.asSelf(method, prefPath(prefSelfID), body)
		if !slices.Equal(p.roles, []string{domain.RoleUser, domain.RoleAdmin}) {
			t.Errorf("%s: expected the guard with roles user and admin, got %v", method, p.roles)
		}
	}
}

// C4: el PUT del perfil ignora main_currency.
func TestUpdateUser_DoesNotChangeTheMainCurrency(t *testing.T) {
	p := newPrefPorts()
	w := p.asSelf(http.MethodPut, userPath(prefSelfID), `{"first_name":"Otra","main_currency":"EUR"}`)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body)
	}
	if u := p.users[uuid.MustParse(prefSelfID)]; u.FirstName != "Otra" || u.MainCurrency != money.COP {
		t.Fatalf("expected only the name to change, got %q %q", u.FirstName, u.MainCurrency)
	}
}

// C5: ni el perfil ni el listado incluyen la moneda.
func TestProfileResponses_DoNotIncludeTheMainCurrency(t *testing.T) {
	p := newPrefPorts()
	for _, u := range p.users {
		u.MainCurrency = money.EUR
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"perfil":     p.asSelf(http.MethodGet, userPath(prefSelfID), ""),
		"actualizar": p.asSelf(http.MethodPut, userPath(prefSelfID), `{"first_name":"Otra"}`),
		"listado":    p.asAdmin(http.MethodGet, "/api/v1/users", ""),
	} {
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `"first_name"`) {
			t.Fatalf("%s: expected 200 with user data, got %d: %s", name, w.Code, body)
		}
		if strings.Contains(body, "main_currency") || strings.Contains(body, string(money.EUR)) {
			t.Fatalf("%s: response includes the main currency: %s", name, body)
		}
	}
}
