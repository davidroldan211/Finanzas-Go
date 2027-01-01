package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func abortWith(app *AppError) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", nil)
	Abort(c, app)
	return w
}

func TestRateLimited_HeaderAndMessage(t *testing.T) {
	cases := []struct {
		name   string
		wait   time.Duration
		header string
		text   string
	}{
		{"minutos exactos", 12 * time.Minute, "720", "12 minutos"},
		{"redondea el mensaje hacia arriba", 11*time.Minute + time.Second, "661", "12 minutos"},
		{"redondea la cabecera hacia arriba", 90*time.Second + time.Millisecond, "91", "2 minutos"},
		{"un minuto en singular", time.Minute, "60", "1 minuto"},
		{"menos de un minuto", 5 * time.Second, "5", "1 minuto"},
		{"menos de un segundo", time.Millisecond, "1", "1 minuto"},
		{"espera vencida", -time.Second, "1", "1 minuto"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := abortWith(RateLimited(tc.wait))

			if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != tc.header {
				t.Fatalf("expected 429 with Retry-After %s, got %d, %q", tc.header, w.Code, w.Header().Get("Retry-After"))
			}
			want := `{"error":{"code":"rate_limited","message":"Demasiados intentos. Intenta de nuevo en ` + tc.text + `."}}`
			if w.Body.String() != want {
				t.Fatalf("expected %s, got %s", want, w.Body.String())
			}
		})
	}
}

func TestAbort_WithoutRetryAfter_SendsNoHeader(t *testing.T) {
	for _, app := range []*AppError{Unauthorized(""), TooManyRequests("Espera un minuto antes de pedir otro código.")} {
		if got, ok := abortWith(app).Header()["Retry-After"]; ok {
			t.Fatalf("%s: expected no Retry-After, got %v", app.Code, got)
		}
	}
}
