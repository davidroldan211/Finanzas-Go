package domain

import (
	"errors"
	"maps"
	"testing"

	"finanzas-api/internal/shared/money"
)

func TestNewUser_StartsWithDefaultCurrency(t *testing.T) {
	u, err := NewUser("ana@ejemplo.co", "Ana", "Pérez", "hashed", "")
	if err != nil {
		t.Fatalf("NewUser returned error: %v", err)
	}
	if u.MainCurrency != money.COP {
		t.Fatalf("expected %q, got %q", money.COP, u.MainCurrency)
	}
}

func TestParseMainCurrency_Normalizes(t *testing.T) {
	got, err := ParseMainCurrency(" usd ")
	if err != nil {
		t.Fatalf("ParseMainCurrency returned error: %v", err)
	}
	if got != money.USD {
		t.Fatalf("expected %q, got %q", money.USD, got)
	}
}

func TestParseMainCurrency_Invalid(t *testing.T) {
	const (
		required    = "la moneda principal es obligatoria"
		unsupported = "moneda no admitida; usa COP, USD o EUR"
	)
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"vacía", "", required},
		{"solo espacios", "   ", required},
		{"no admitida", "JPY", unsupported},
		{"código desconocido", "XYZ", unsupported},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMainCurrency(tc.raw)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("expected *ValidationError, got %v", err)
			}
			if want := map[string]string{"main_currency": tc.want}; !maps.Equal(ve.Fields, want) {
				t.Fatalf("expected fields %v, got %v", want, ve.Fields)
			}
			if got != "" {
				t.Fatalf("expected no currency, got %q", got)
			}
		})
	}
}
