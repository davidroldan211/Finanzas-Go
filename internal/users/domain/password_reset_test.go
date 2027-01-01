package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseEmail_Normalizes(t *testing.T) {
	got, err := ParseEmail("  Ana@Ejemplo.CO ")
	if err != nil || got != "ana@ejemplo.co" {
		t.Fatalf("expected normalized email, got %q, %v", got, err)
	}
}

func TestParseEmail_Rejects(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"vacío", "  ", "el email es obligatorio"},
		{"sin arroba", "ana.ejemplo.co", "formato de email inválido"},
		{"con nombre visible", "Ana <ana@ejemplo.co>", "formato de email inválido"},
		{"dominio sin punto", "ana@localhost", "formato de email inválido"},
		{"con salto de línea", "ana@ejemplo.co\r\nBcc: otro@ejemplo.co", "formato de email inválido"},
		{"255 caracteres", strings.Repeat("a", 255-len("@ejemplo.co")) + "@ejemplo.co", "el email es demasiado largo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseEmail(tc.raw)

			var ve *ValidationError
			if !errors.As(err, &ve) || got != "" {
				t.Fatalf("expected a ValidationError and no email, got %q, %v", got, err)
			}
			if len(ve.Fields) != 1 || ve.Fields["email"] != tc.want {
				t.Fatalf("expected email=%q, got %v", tc.want, ve.Fields)
			}
		})
	}
}
