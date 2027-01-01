// Package money define la moneda (SPEC 07): qué monedas se admiten y cómo se
// leen. Solo usa la librería estándar, así que domain y application pueden
// importarlo. Los montos, con sus decimales y su redondeo, los definirá la
// spec de Cuentas.
package money

import (
	"errors"
	"strings"
)

// Currency es una moneda admitida, por su código ISO 4217.
type Currency string

// Lista de monedas admitidas. Nunca se quita una sin una migración que
// reasigne a sus usuarios. Agregar una es una constante, su caso en
// ParseCurrency y su prueba.
const (
	COP Currency = "COP"
	USD Currency = "USD"
	EUR Currency = "EUR"

	// DefaultCurrency es la moneda principal de un usuario nuevo.
	DefaultCurrency = COP
)

// ErrUnsupportedCurrency indica que el código no es de una moneda admitida.
var ErrUnsupportedCurrency = errors.New("unsupported currency")

// ParseCurrency acepta mayúsculas o minúsculas y espacios alrededor.
// Devuelve ErrUnsupportedCurrency si el código no está en la lista.
func ParseCurrency(raw string) (Currency, error) {
	switch c := Currency(strings.ToUpper(strings.TrimSpace(raw))); c {
	case COP, USD, EUR:
		return c, nil
	default:
		return "", ErrUnsupportedCurrency
	}
}
