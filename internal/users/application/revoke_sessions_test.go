package application

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"finanzas-api/internal/users/domain"
	"finanzas-api/internal/users/port/in"

	"github.com/google/uuid"
)

// revokeWorld registra en orden lo que Update y Delete hacen con el usuario
// y con sus sesiones.
func revokeWorld(t *testing.T, revokeErr error) (svc in.UserService, target *domain.User, admin in.Actor, calls *[]string) {
	t.Helper()
	calls = &[]string{}
	target = &domain.User{ID: uuid.New(), Email: "ana@ejemplo.co", FirstName: "Ana", LastName: "Pérez", Role: domain.RoleUser, IsActive: true}
	repo := &stubUserRepository{
		findByIDFunc: func(ctx context.Context, id uuid.UUID) (*domain.User, error) {
			cp := *target
			return &cp, nil
		},
		updateFunc: func(ctx context.Context, u *domain.User) error { *calls = append(*calls, "update"); return nil },
		deleteFunc: func(ctx context.Context, id uuid.UUID) error { *calls = append(*calls, "delete"); return nil },
	}
	revoker := &stubRevoker{err: revokeErr, onCall: func() { *calls = append(*calls, "revoke-all") }}
	t.Cleanup(func() {
		for _, id := range revoker.revoked {
			if id != target.ID {
				t.Errorf("revoked the sessions of another user: %v", id)
			}
		}
	})
	svc = NewUserService(repo, &stubPasswordHasher{}, &stubStarter{}, nil, nil, nil, nil, nil, revoker, &stubLimiter{})
	return svc, target, in.Actor{ID: uuid.New(), Role: domain.RoleAdmin}, calls
}

func TestUpdate_RevokesSessionsOnlyWhenDeactivating(t *testing.T) {
	yes, no, name, role := true, false, "Ana María", domain.RoleAdmin
	cases := []struct {
		name   string
		active bool // estado antes del cambio
		cmd    in.UpdateUserCommand
		want   []string
	}{
		{"desactivar", true, in.UpdateUserCommand{IsActive: &no}, []string{"update", "revoke-all"}},
		{"desactivar otra vez, para reintentar", false, in.UpdateUserCommand{IsActive: &no}, []string{"update", "revoke-all"}},
		{"activar", false, in.UpdateUserCommand{IsActive: &yes}, []string{"update"}},
		{"cambiar el nombre", true, in.UpdateUserCommand{FirstName: &name}, []string{"update"}},
		{"cambiar el rol", true, in.UpdateUserCommand{Role: &role}, []string{"update"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, target, admin, calls := revokeWorld(t, nil)
			target.IsActive = tc.active
			tc.cmd.ID = target.ID
			if _, err := svc.Update(context.Background(), admin, tc.cmd); err != nil {
				t.Fatalf("Update returned error: %v", err)
			}
			if !reflect.DeepEqual(*calls, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, *calls)
			}
		})
	}
}

func TestDelete_RevokesSessionsFirst(t *testing.T) {
	svc, target, _, calls := revokeWorld(t, nil)
	if err := svc.Delete(context.Background(), target.ID); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	if want := []string{"revoke-all", "delete"}; !reflect.DeepEqual(*calls, want) {
		t.Fatalf("expected %v, got %v", want, *calls)
	}
}

// Si no se pudieron cerrar las sesiones, el admin se entera y puede repetir
// la petición.
func TestRevokeFails_ErrorPropagates(t *testing.T) {
	boom, no := errors.New("db down"), false

	svc, target, admin, _ := revokeWorld(t, boom)
	if _, err := svc.Update(context.Background(), admin, in.UpdateUserCommand{ID: target.ID, IsActive: &no}); !errors.Is(err, boom) {
		t.Fatalf("Update: expected the error, got %v", err)
	}

	svc, target, _, calls := revokeWorld(t, boom)
	if err := svc.Delete(context.Background(), target.ID); !errors.Is(err, boom) {
		t.Fatalf("Delete: expected the error, got %v", err)
	}
	if want := []string{"revoke-all"}; !reflect.DeepEqual(*calls, want) {
		t.Fatalf("the user must not be deleted, got %v", *calls)
	}
}
