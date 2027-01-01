package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestAbort_AppError(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)

	Abort(c, NotFound("Usuario no encontrado."))

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"code":"not_found"`) {
		t.Fatalf("expected body to contain code not_found, got %s", body)
	}
	if !strings.Contains(body, "Usuario no encontrado.") {
		t.Fatalf("expected body to contain message, got %s", body)
	}
}

func TestAbort_PlainError_Returns500WithoutLeakingMessage(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)

	Abort(c, errors.New("conexión rechazada por la base de datos en 10.0.0.5"))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"code":"internal_error"`) {
		t.Fatalf("expected body to contain code internal_error, got %s", body)
	}
	if strings.Contains(body, "10.0.0.5") {
		t.Fatalf("internal error message leaked to the client: %s", body)
	}
}

func TestAbortWith(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x", nil)

	AbortWith(c, Conflict("El email ya está registrado."))

	if w.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, w.Code)
	}
}

type bindTestPayload struct {
	Email string `json:"email" binding:"required,email"`
	Name  string `json:"name" binding:"required"`
}

func TestBindJSON_ValidationError_PopulatesFields(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"email":"not-an-email"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var dst bindTestPayload
	ok := BindJSON(c, &dst)

	if ok {
		t.Fatal("expected BindJSON to return false on validation error")
	}
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected status %d, got %d", http.StatusUnprocessableEntity, w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"fields"`) {
		t.Fatalf("expected body to contain fields map, got %s", body)
	}
	if !strings.Contains(body, `"email"`) {
		t.Fatalf("expected fields to mention email, got %s", body)
	}
}

// Los campos se nombran como en el JSON que mandó el cliente, también si
// llevan guion bajo.
func TestBindJSON_ValidationError_UsesJSONNames(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var dst struct {
		Email       string `json:"email" binding:"required"`
		NewPassword string `json:"new_password,omitempty" binding:"required"`
		NoTag       string `binding:"required"`
	}
	if BindJSON(c, &dst) {
		t.Fatal("expected BindJSON to return false on validation error")
	}

	var got struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	const msg = "no cumple la regla 'required'"
	want := map[string]string{"email": msg, "new_password": msg, "NoTag": msg}
	if w.Code != http.StatusUnprocessableEntity || !maps.Equal(got.Error.Fields, want) {
		t.Fatalf("expected 422 with %v, got %d with %v", want, w.Code, got.Error.Fields)
	}
}

func TestBindJSON_MalformedBody_ReturnsBadRequest(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`not-json`))
	c.Request.Header.Set("Content-Type", "application/json")

	var dst bindTestPayload
	ok := BindJSON(c, &dst)

	if ok {
		t.Fatal("expected BindJSON to return false on malformed body")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, w.Code)
	}
}

func TestBindJSON_ValidBody_ReturnsTrue(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"email":"a@b.com","name":"A"}`))
	c.Request.Header.Set("Content-Type", "application/json")

	var dst bindTestPayload
	ok := BindJSON(c, &dst)

	if !ok {
		t.Fatal("expected BindJSON to return true on valid body")
	}
	if dst.Email != "a@b.com" {
		t.Fatalf("expected email to be bound, got %q", dst.Email)
	}
}

func TestAbort_LogEscapesLineBreaks(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/x%0Alinea-falsa", nil)

	Abort(c, errors.New("fallo\notra-linea"))

	if got := strings.Count(buf.String(), "\n"); got != 1 {
		t.Fatalf("expected a single log line, got %d: %q", got, buf.String())
	}
	if !strings.Contains(buf.String(), `/x\nlinea-falsa`) {
		t.Fatalf("expected escaped path in log, got %q", buf.String())
	}
}
