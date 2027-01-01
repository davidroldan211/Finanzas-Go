package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseNewEmail_Normalizes(t *testing.T) {
	got, err := ParseNewEmail("  Nueva@Ejemplo.co ", "ana@ejemplo.co")
	if err != nil || got != "nueva@ejemplo.co" {
		t.Fatalf("expected normalized email, got %q, %v", got, err)
	}
}

func TestParseNewEmail_Rejects(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"vacío", "  ", "el email es obligatorio"},
		{"sin arroba", "nueva.ejemplo.co", "formato de email inválido"},
		{"con nombre visible", "Ana <nueva@ejemplo.co>", "formato de email inválido"},
		{"dominio sin punto", "nueva@localhost", "formato de email inválido"},
		{"con salto de línea", "nueva@ejemplo.co\r\nBcc: otro@ejemplo.co", "formato de email inválido"},
		{"255 caracteres", strings.Repeat("a", 255-len("@ejemplo.co")) + "@ejemplo.co", "el email es demasiado largo"},
		{"igual al actual", "ana@ejemplo.co", "ese ya es tu correo"},
		{"igual al actual con otras mayúsculas", " ANA@Ejemplo.co ", "ese ya es tu correo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseNewEmail(tc.raw, "ana@ejemplo.co")

			var ve *ValidationError
			if !errors.As(err, &ve) || got != "" {
				t.Fatalf("expected a ValidationError and no email, got %q, %v", got, err)
			}
			if len(ve.Fields) != 1 || ve.Fields["new_email"] != tc.want {
				t.Fatalf("expected new_email=%q, got %v", tc.want, ve.Fields)
			}
		})
	}
}
