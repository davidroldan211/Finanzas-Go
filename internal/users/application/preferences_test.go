package application

import (
	"context"
	"errors"
	"slices"
	"testing"

	"finanzas-api/internal/shared/money"
	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

// preferencesWorld arma el servicio con un repositorio que registra cada
// lectura y cada escritura de las preferencias.
type preferencesWorld struct {
	svc      in.UserService
	findErr  error
	setErr   error
	finds    []uuid.UUID
	writes   []currencyWrite
	currency money.Currency
}

type currencyWrite struct {
	userID   uuid.UUID
	currency money.Currency
}

func newPreferencesWorld() *preferencesWorld {
	w := &preferencesWorld{currency: money.COP}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			w.finds = append(w.finds, id)
			if w.findErr != nil {
				return nil, w.findErr
			}
			return &domain.User{ID: id, MainCurrency: w.currency}, nil
		},
		setMainCurrencyFunc: func(ctx context.Context, id uuid.UUID, currency money.Currency) error {
			w.writes = append(w.writes, currencyWrite{userID: id, currency: currency})
			return w.setErr
		},
	}
	w.svc = newTestService(repo, &stubPasswordHasher{}, &stubStarter{})
	return w
}

func (w *preferencesWorld) assertUntouched(t *testing.T) {
	t.Helper()
	if len(w.finds) != 0 || len(w.writes) != 0 {
		t.Fatalf("expected no repository calls, got finds=%v writes=%v", w.finds, w.writes)
	}
}

func update(w *preferencesWorld, actor in.Actor, userID uuid.UUID, currency string) (domain.Preferences, error) {
	return w.svc.UpdatePreferences(context.Background(), actor,
		in.UpdatePreferencesCommand{UserID: userID, MainCurrency: currency})
}

func newUserActor() in.Actor  { return in.Actor{ID: uuid.New(), Role: domain.RoleUser} }
func newAdminActor() in.Actor { return in.Actor{ID: uuid.New(), Role: domain.RoleAdmin} }

func TestPreferences_OwnerReadsAndChanges(t *testing.T) {
	for name, actor := range map[string]in.Actor{"user": newUserActor(), "admin": newAdminActor()} {
		t.Run(name, func(t *testing.T) {
			w := newPreferencesWorld()

			got, err := w.svc.GetPreferences(context.Background(), actor, actor.ID)
			if err != nil {
				t.Fatalf("GetPreferences returned error: %v", err)
			}
			if got != (domain.Preferences{MainCurrency: money.COP}) {
				t.Fatalf("expected COP, got %+v", got)
			}
			if !slices.Equal(w.finds, []uuid.UUID{actor.ID}) {
				t.Fatalf("expected one read of the actor, got %v", w.finds)
			}

			got, err = update(w, actor, actor.ID, " usd ")
			if err != nil {
				t.Fatalf("UpdatePreferences returned error: %v", err)
			}
			if got != (domain.Preferences{MainCurrency: money.USD}) {
				t.Fatalf("expected USD, got %+v", got)
			}
			want := []currencyWrite{{userID: actor.ID, currency: money.USD}}
			if !slices.Equal(w.writes, want) {
				t.Fatalf("expected writes %v, got %v", want, w.writes)
			}
		})
	}
}

// C1: quien no puede ver al usuario recibe lo mismo que con uno inexistente,
// aunque la moneda pedida sea inválida.
func TestPreferences_StrangerGetsNotFoundWithoutTouchingRepository(t *testing.T) {
	for name, actor := range map[string]in.Actor{"other user": newUserActor(), "empty actor": {}} {
		t.Run(name, func(t *testing.T) {
			w := newPreferencesWorld()
			target := uuid.New()

			got, err := w.svc.GetPreferences(context.Background(), actor, target)
			if !errors.Is(err, domain.ErrUserNotFound) || got != (domain.Preferences{}) {
				t.Fatalf("GetPreferences: expected ErrUserNotFound, got %+v, %v", got, err)
			}

			for _, currency := range []string{"USD", "JPY", ""} {
				got, err = update(w, actor, target, currency)
				if !errors.Is(err, domain.ErrUserNotFound) || got != (domain.Preferences{}) {
					t.Fatalf("UpdatePreferences(%q): expected ErrUserNotFound, got %+v, %v", currency, got, err)
				}
				var ve *domain.ValidationError
				if errors.As(err, &ve) {
					t.Fatalf("UpdatePreferences(%q): must not validate for a stranger", currency)
				}
			}
			w.assertUntouched(t)
		})
	}
}

// C2: un admin lee las preferencias de otro, pero no las cambia.
func TestPreferences_AdminReadsOtherUser(t *testing.T) {
	w := newPreferencesWorld()
	w.currency = money.EUR
	target := uuid.New()

	got, err := w.svc.GetPreferences(context.Background(), newAdminActor(), target)

	if err != nil {
		t.Fatalf("GetPreferences returned error: %v", err)
	}
	if got != (domain.Preferences{MainCurrency: money.EUR}) {
		t.Fatalf("expected EUR, got %+v", got)
	}
	if !slices.Equal(w.finds, []uuid.UUID{target}) {
		t.Fatalf("expected one read of the target, got %v", w.finds)
	}
}

func TestUpdatePreferences_AdminOnOtherUser_ReturnsNotOwner(t *testing.T) {
	for _, currency := range []string{"USD", "JPY", ""} {
		w := newPreferencesWorld()

		got, err := update(w, newAdminActor(), uuid.New(), currency)

		if !errors.Is(err, domain.ErrNotOwner) || got != (domain.Preferences{}) {
			t.Fatalf("UpdatePreferences(%q): expected ErrNotOwner, got %+v, %v", currency, got, err)
		}
		w.assertUntouched(t)
	}
}

// C3: solo se guarda una moneda de la lista.
func TestUpdatePreferences_UnsupportedCurrency_IsNotSaved(t *testing.T) {
	for _, currency := range []string{"", "   ", "JPY", "XYZ", "US"} {
		w := newPreferencesWorld()
		actor := newUserActor()

		got, err := update(w, actor, actor.ID, currency)

		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("UpdatePreferences(%q): expected *ValidationError, got %v", currency, err)
		}
		if ve.Fields["main_currency"] == "" {
			t.Fatalf("UpdatePreferences(%q): expected an error on main_currency, got %v", currency, ve.Fields)
		}
		if got != (domain.Preferences{}) {
			t.Fatalf("UpdatePreferences(%q): expected empty preferences, got %+v", currency, got)
		}
		w.assertUntouched(t)
	}
}

func TestPreferences_NilUserID(t *testing.T) {
	w := newPreferencesWorld()

	got, err := w.svc.GetPreferences(context.Background(), newAdminActor(), uuid.Nil)
	if !errors.Is(err, domain.ErrInvalidUserID) || got != (domain.Preferences{}) {
		t.Fatalf("GetPreferences: expected ErrInvalidUserID, got %+v, %v", got, err)
	}
	got, err = update(w, newAdminActor(), uuid.Nil, "USD")
	if !errors.Is(err, domain.ErrInvalidUserID) || got != (domain.Preferences{}) {
		t.Fatalf("UpdatePreferences: expected ErrInvalidUserID, got %+v, %v", got, err)
	}
	w.assertUntouched(t)
}

func TestPreferences_RepositoryErrorsPropagate(t *testing.T) {
	for name, repoErr := range map[string]error{
		"not found":      domain.ErrUserNotFound,
		"infrastructure": errors.New("db down"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newPreferencesWorld()
			w.findErr, w.setErr = repoErr, repoErr
			actor := newUserActor()

			got, err := w.svc.GetPreferences(context.Background(), actor, actor.ID)
			if !errors.Is(err, repoErr) || got != (domain.Preferences{}) {
				t.Fatalf("GetPreferences: expected %v, got %+v, %v", repoErr, got, err)
			}
			got, err = update(w, actor, actor.ID, "USD")
			if !errors.Is(err, repoErr) || got != (domain.Preferences{}) {
				t.Fatalf("UpdatePreferences: expected %v, got %+v, %v", repoErr, got, err)
			}
		})
	}
}
