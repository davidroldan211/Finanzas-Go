package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func TestNewSession(t *testing.T) {
	userID := uuid.New()
	s := NewSession(userID, "hash", t0)

	if s.UserID != userID || s.TokenHash != "hash" {
		t.Fatalf("identity fields not set: %+v", s)
	}
	if !s.CreatedAt.Equal(t0) || !s.LastUsedAt.Equal(t0) || !s.ExpiresAt.Equal(t0.Add(30*day)) {
		t.Fatalf("expected created and used now and a 30-day limit, got %+v", s)
	}
	if !s.IsValid(t0) || s.NeedsTouch(t0) {
		t.Fatal("a new session must be valid and need no touch")
	}
}

func TestSession_IsValid(t *testing.T) {
	cases := []struct {
		name     string
		lastUsed time.Time
		at       time.Time
		want     bool
	}{
		{"un instante antes de 7 días sin uso", t0, t0.Add(7*day - time.Nanosecond), true},
		{"justo a los 7 días sin uso", t0, t0.Add(7 * day), false},
		{"más de 7 días desde que entró, usada ayer", t0.Add(9 * day), t0.Add(10 * day), true},
		{"un instante antes de los 30 días, recién usada", t0.Add(30*day - time.Minute), t0.Add(30*day - time.Nanosecond), true},
		{"justo a los 30 días, usada hace un minuto", t0.Add(30*day - time.Minute), t0.Add(30 * day), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession(uuid.New(), "hash", t0)
			s.LastUsedAt = tc.lastUsed
			if got := s.IsValid(tc.at); got != tc.want {
				t.Fatalf("IsValid = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSession_NeedsTouch(t *testing.T) {
	s := NewSession(uuid.New(), "hash", t0)
	for after, want := range map[time.Duration]bool{
		59 * time.Minute:            false,
		time.Hour - time.Nanosecond: false,
		60 * time.Minute:            true,
		3 * day:                     true,
	} {
		if got := s.NeedsTouch(t0.Add(after)); got != want {
			t.Errorf("NeedsTouch after %v = %v, want %v", after, got, want)
		}
	}
}
