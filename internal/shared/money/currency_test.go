package money

import (
	"errors"
	"testing"
)

func TestParseCurrency(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    Currency
		wantErr error
	}{
		{name: "COP", raw: "COP", want: COP},
		{name: "USD", raw: "USD", want: USD},
		{name: "EUR", raw: "EUR", want: EUR},
		{name: "minúsculas", raw: "usd", want: USD},
		{name: "mayúsculas y minúsculas", raw: "Eur", want: EUR},
		{name: "espacios alrededor", raw: " USD ", want: USD},
		{name: "vacía", raw: "", wantErr: ErrUnsupportedCurrency},
		{name: "solo espacios", raw: "   ", wantErr: ErrUnsupportedCurrency},
		{name: "moneda no admitida", raw: "JPY", wantErr: ErrUnsupportedCurrency},
		{name: "código desconocido", raw: "XYZ", wantErr: ErrUnsupportedCurrency},
		{name: "dos letras", raw: "US", wantErr: ErrUnsupportedCurrency},
		{name: "cuatro letras", raw: "USDX", wantErr: ErrUnsupportedCurrency},
		{name: "espacio en medio", raw: "U SD", wantErr: ErrUnsupportedCurrency},
		{name: "símbolo", raw: "$", wantErr: ErrUnsupportedCurrency},
		// U+0405 se ve igual que la S latina, pero es otra letra.
		{name: "letra cirílica parecida", raw: "U\u0405D", wantErr: ErrUnsupportedCurrency},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCurrency(tt.raw)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseCurrency(%q) error = %v, se esperaba %v", tt.raw, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseCurrency(%q) = %q, se esperaba %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestDefaultCurrency(t *testing.T) {
	if DefaultCurrency != COP {
		t.Errorf("DefaultCurrency = %q, se esperaba %q", DefaultCurrency, COP)
	}

	got, err := ParseCurrency(string(DefaultCurrency))
	if err != nil {
		t.Fatalf("ParseCurrency(DefaultCurrency) error = %v", err)
	}
	if got != DefaultCurrency {
		t.Errorf("ParseCurrency(DefaultCurrency) = %q, se esperaba %q", got, DefaultCurrency)
	}
}
