package email

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"
)

// DefaultAsyncTimeout es el tiempo máximo de un envío en segundo plano.
const DefaultAsyncTimeout = 10 * time.Second

// codeSender es lo que AsyncSender envuelve: cualquier implementación de
// verification/port/out.EmailSender.
type codeSender interface {
	SendVerificationCode(ctx context.Context, to, code string) error
}

// AsyncSender decora un EmailSender para que el envío no bloquee la
// petición HTTP (SPEC 02, A5): el tiempo de respuesta no depende del SMTP.
// Cada envío corre en una goroutine con su propio plazo, desligado de la
// cancelación de la petición, y SendVerificationCode devuelve nil de
// inmediato.
type AsyncSender struct {
	inner   codeSender
	timeout time.Duration
	logf    func(format string, args ...any)
	wg      sync.WaitGroup
}

// NewAsyncSender envuelve inner con un timeout por envío.
func NewAsyncSender(inner codeSender, timeout time.Duration) *AsyncSender {
	return &AsyncSender{inner: inner, timeout: timeout, logf: log.Printf}
}

// SendVerificationCode lanza el envío y devuelve nil sin esperar. Si el
// envío falla, el error se registra sin el destinatario ni el código.
func (a *AsyncSender) SendVerificationCode(ctx context.Context, to, code string) error {
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				a.logf("email: el envío del código de verificación entró en pánico")
			}
		}()

		// WithoutCancel: la petición HTTP termina antes que el envío.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.timeout)
		defer cancel()
		if err := a.inner.SendVerificationCode(ctx, to, code); err != nil {
			a.logf("email: no se pudo enviar el código de verificación: %s", redact(err.Error(), to, code))
		}
	}()
	return nil
}

// Wait espera a que terminen los envíos en curso. Lo usan las pruebas y
// sirve para un apagado ordenado.
func (a *AsyncSender) Wait() { a.wg.Wait() }

// redact quita del mensaje de error el destinatario y el código, por si un
// adaptador o un servidor SMTP los repite (C2, C7).
func redact(msg, to, code string) string {
	if to != "" {
		msg = strings.ReplaceAll(msg, to, "[destinatario]")
	}
	if code != "" {
		msg = strings.ReplaceAll(msg, code, "[código]")
	}
	return msg
}
