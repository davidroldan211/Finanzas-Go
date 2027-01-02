package http

import (
	"testing"
	"time"
)

// Postgres devuelve las fechas en la zona local del servidor. La respuesta
// termina en Z, así que la hora tiene que ser la de UTC.
func TestToUserResponse_DatesInAnotherZone_AreConvertedToUTC(t *testing.T) {
	bogota := time.FixedZone("-05", -5*60*60)
	user := *fixedUser
	user.CreatedAt = time.Date(2027, 1, 1, 19, 10, 35, 987654321, bogota)
	user.UpdatedAt = time.Date(2027, 1, 31, 23, 59, 59, 0, bogota)

	got := toUserResponse(&user)

	if want := "2027-01-02T00:10:35Z"; got.CreatedAt != want {
		t.Errorf("created_at: expected %s, got %s", want, got.CreatedAt)
	}
	if want := "2027-02-01T04:59:59Z"; got.UpdatedAt != want {
		t.Errorf("updated_at: expected %s, got %s", want, got.UpdatedAt)
	}
}
