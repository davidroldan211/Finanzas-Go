package attempts

import (
	"testing"
	"time"
)

// La tabla repite a propósito los valores de la sección 2 de SPEC 05:
// cambiar un tope debe ser una decisión, no un descuido.
func TestRules_MatchTheSpec(t *testing.T) {
	cases := []struct {
		rule   Rule
		name   string
		max    int
		window time.Duration
	}{
		{LoginEmailIP, "login.email_ip", 5, 15 * time.Minute},
		{LoginEmail, "login.email", 50, time.Hour},
		{LoginIP, "login.ip", 100, 15 * time.Minute},
		{RegisterIP, "register.ip", 20, time.Hour},
		{PasswordUser, "password.user", 5, 15 * time.Minute},
		{CodeRequestAccount, "code_request.account", 5, time.Hour},
		{CodeRequestIP, "code_request.ip", 20, time.Hour},
		{CodeConfirmAccount, "code_confirm.account", 15, time.Hour},
		{CodeConfirmIP, "code_confirm.ip", 100, 15 * time.Minute},
	}
	names := map[string]bool{}
	for _, tc := range cases {
		if want := (Rule{Name: tc.name, Max: tc.max, Window: tc.window}); tc.rule != want {
			t.Errorf("expected %+v, got %+v", want, tc.rule)
		}
		if names[tc.rule.Name] {
			t.Errorf("duplicated rule name %q: the counters would mix", tc.rule.Name)
		}
		names[tc.rule.Name] = true
	}
}

func TestRule_For_CombinesWithoutAmbiguity(t *testing.T) {
	a, b := LoginEmailIP.For("ana@ejemplo.co", "10.0.0.1"), LoginEmailIP.For("ana@ejemplo.co1", "0.0.0.1")
	if a == b {
		t.Fatal("two different combinations must not share a key")
	}
	if a.Rule != LoginEmailIP || a != LoginEmailIP.For("ana@ejemplo.co", "10.0.0.1") {
		t.Fatalf("expected a stable key for the same subject, got %+v", a)
	}
}

func TestIPSubject(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"IPv4", "203.0.113.7", "203.0.113.7"},
		{"IPv4 con espacios", " 203.0.113.7 ", "203.0.113.7"},
		{"IPv4 escrita como IPv6", "::ffff:203.0.113.7", "203.0.113.7"},
		{"IPv6", "2001:db8:1:2:aaaa::1", "2001:db8:1:2::/64"},
		{"otra IPv6 del mismo /64", "2001:db8:1:2:bbbb:cccc:dddd:2", "2001:db8:1:2::/64"},
		{"IPv6 de otro /64", "2001:db8:1:3::1", "2001:db8:1:3::/64"},
		{"IPv6 con zona", "fe80::1%en0", "fe80::/64"},
		{"no es una IP", "desconocida", "desconocida"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IPSubject(tc.in); got != tc.want {
				t.Fatalf("IPSubject(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestEmailSubject_IgnoresCaseAndSpaces(t *testing.T) {
	if got := EmailSubject("  Ana@Ejemplo.CO "); got != "ana@ejemplo.co" {
		t.Fatalf("unexpected subject %q", got)
	}
}
