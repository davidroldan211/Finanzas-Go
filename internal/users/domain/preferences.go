package domain

import (
	"strings"

	"finanzas-api/internal/shared/money"
)

// Preferences son las preferencias de un usuario (SPEC 07).
type Preferences struct {
	MainCurrency money.Currency
}

// ParseMainCurrency valida la moneda principal que pide un usuario. Los
// errores van en el campo main_currency.
func ParseMainCurrency(raw string) (money.Currency, error) {
	currency, err := money.ParseCurrency(raw)
	if err == nil {
		return currency, nil
	}
	msg := "moneda no admitida; usa COP, USD o EUR"
	if strings.TrimSpace(raw) == "" {
		msg = "la moneda principal es obligatoria"
	}
	return "", &ValidationError{Fields: map[string]string{"main_currency": msg}}
}
