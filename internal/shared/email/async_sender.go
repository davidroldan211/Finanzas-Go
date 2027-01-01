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

// mailSender es lo que AsyncSender envuelve; lo implementa SMTPSender.
type mailSender interface {
	SendVerificationCode(ctx context.Context, to, code string) error
	SendEmailChangedNotice(ctx context.Context, to string) error
	SendPasswordResetCode(ctx context.Context, to, code string) error
	SendPasswordChangedNotice(ctx context.Context, to string) error
}

// AsyncSender decora un mailSender para que el envío no bloquee la
// petición HTTP (SPEC 02, A5): el tiempo de respuesta no depende del SMTP.
// Cada envío corre en una goroutine con su propio plazo, desligado de la
// cancelación de la petición, y cada método devuelve nil de inmediato.
type AsyncSender struct {
	inner   mailSender
	timeout time.Duration
	logf    func(format string, args ...any)
	wg      sync.WaitGroup
}

// NewAsyncSender envuelve inner con un timeout por envío.
func NewAsyncSender(inner mailSender, timeout time.Duration) *AsyncSender {
	return &AsyncSender{inner: inner, timeout: timeout, logf: log.Printf}
}

// SendVerificationCode lanza el envío y devuelve nil sin esperar. Si el
// envío falla, el error se registra sin el destinatario ni el código.
func (a *AsyncSender) SendVerificationCode(ctx context.Context, to, code string) error {
	a.background(ctx, "el código de verificación", to, code, func(ctx context.Context) error {
		return a.inner.SendVerificationCode(ctx, to, code)
	})
	return nil
}

// SendEmailChangedNotice lanza el aviso y devuelve nil sin esperar. Si el
// envío falla, el error se registra sin el destinatario (SPEC 03, C11).
func (a *AsyncSender) SendEmailChangedNotice(ctx context.Context, to string) error {
	a.background(ctx, "el aviso de cambio de correo", to, "", func(ctx context.Context) error {
		return a.inner.SendEmailChangedNotice(ctx, to)
	})
	return nil
}

// SendPasswordResetCode lanza el envío y devuelve nil sin esperar. Si el
// envío falla, el error se registra sin el destinatario ni el código (SPEC
// 06, C11).
func (a *AsyncSender) SendPasswordResetCode(ctx context.Context, to, code string) error {
	a.background(ctx, "el código para cambiar la contraseña", to, code, func(ctx context.Context) error {
		return a.inner.SendPasswordResetCode(ctx, to, code)
	})
	return nil
}

// SendPasswordChangedNotice lanza el aviso y devuelve nil sin esperar. Si el
// envío falla, el error se registra sin el destinatario (SPEC 06, C11).
func (a *AsyncSender) SendPasswordChangedNotice(ctx context.Context, to string) error {
	a.background(ctx, "el aviso de cambio de contraseña", to, "", func(ctx context.Context) error {
		return a.inner.SendPasswordChangedNotice(ctx, to)
	})
	return nil
}

// background corre send en una goroutine con su propio plazo. what nombra
// el correo en los logs; to y code solo se usan para quitarlos del error.
func (a *AsyncSender) background(ctx context.Context, what, to, code string, send func(context.Context) error) {
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				a.logf("email: el envío de %s entró en pánico", what)
			}
		}()

		// WithoutCancel: la petición HTTP termina antes que el envío.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.timeout)
		defer cancel()
		if err := send(ctx); err != nil {
			a.logf("email: no se pudo enviar %s: %s", what, redact(err.Error(), to, code))
		}
	}()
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
