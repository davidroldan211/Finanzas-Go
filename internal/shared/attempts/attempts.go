// Package attempts define los topes de intentos (SPEC 05): qué se cuenta,
// cuánto se permite y durante cuánto tiempo. Solo usa la librería estándar,
// así que application puede importarlo. Quien cuenta es el adaptador de
// attempts/postgres, a través del puerto que define cada módulo.
package attempts

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// Rule es un tope: hasta Max intentos en una ventana fija que empieza con
// el primero. Name identifica la regla en los contadores y en los logs.
type Rule struct {
	Name   string
	Max    int
	Window time.Duration
}

// Key es lo que se cuenta: una regla aplicada a un sujeto (un correo, una
// IP, un usuario o una combinación). Subject es un dato personal: nunca se
// guarda ni se registra en claro.
type Key struct {
	Rule    Rule
	Subject string
}

// For aplica la regla a un sujeto. Varias partes forman un solo sujeto; el
// separador no aparece en correos ni IPs, así que dos combinaciones
// distintas no pueden coincidir.
func (r Rule) For(subject ...string) Key {
	return Key{Rule: r, Subject: strings.Join(subject, "\x00")}
}

// LimitError indica que una clave llegó a su tope. RetryAfter es lo que
// falta para que termine la ventana.
type LimitError struct {
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("attempt limit reached, retry after %s", e.RetryAfter)
}

// ipv6SubjectBits es el prefijo con el que se agrupan las IPv6: un solo
// cliente suele tener un /64 completo y podría cambiar de dirección en cada
// intento.
const ipv6SubjectBits = 64

// IPSubject normaliza una IP para contarla: IPv4 completa, también si viene
// escrita como IPv6, e IPv6 por su prefijo /64. Un valor que no es una IP
// se cuenta tal cual.
func IPSubject(ip string) string {
	ip = strings.TrimSpace(ip)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.Prefix(ipv6SubjectBits)
	if err != nil {
		return addr.String()
	}
	return prefix.String()
}

// EmailSubject normaliza un correo para contarlo: cambiar mayúsculas o
// agregar espacios no da intentos nuevos.
func EmailSubject(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
