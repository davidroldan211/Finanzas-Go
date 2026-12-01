// Package email agrupa los adaptadores de salida de envío de correo. Hoy lo
// usa verification (SPEC 02); la recuperación de contraseña (HU-04) lo
// reutilizará.
package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"finanzas-api/internal/verification/domain"
)

// Errores de configuración o de entrada: se detectan antes de conectar.
var (
	// ErrHeaderInjection indica un \r o \n en un valor que va a una
	// cabecera del correo (C11).
	ErrHeaderInjection = errors.New("email: salto de línea en una cabecera")
	// ErrPlaintextRemote indica que, sin RequireTLS, el host no es local:
	// el texto plano solo se permite hacia localhost (C10).
	ErrPlaintextRemote = errors.New("email: texto plano solo hacia localhost")
	// ErrSTARTTLSRequired indica que el servidor no ofrece STARTTLS y la
	// configuración lo exige (C10).
	ErrSTARTTLSRequired = errors.New("email: el servidor SMTP no ofrece STARTTLS")
)

const verificationSubject = "Tu código de verificación de Finanzas-Go"

// SMTPConfig es lo que el adaptador necesita para conectarse. La arma main
// desde config; ningún módulo la conoce.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string // vacío = sin autenticación (Mailpit en local)
	Password string
	From     string
	// RequireTLS exige STARTTLS (TLS 1.2 o más). Si es false, solo se
	// permite texto plano hacia localhost o una IP de loopback.
	RequireTLS bool
}

// SMTPSender implementa verification/port/out.EmailSender con net/smtp, sin
// dependencias externas. Envía de forma síncrona; AsyncSender lo envuelve
// para que la respuesta HTTP no espere al servidor SMTP.
type SMTPSender struct {
	cfg SMTPConfig
	now func() time.Time
}

// NewSMTPSender construye el adaptador. No se conecta hasta el primer envío.
func NewSMTPSender(cfg SMTPConfig) *SMTPSender {
	return &SMTPSender{cfg: cfg, now: time.Now}
}

// SendVerificationCode envía el código a to. Los errores que devuelve nunca
// incluyen el destinatario ni el código: de un rechazo del servidor solo se
// conserva el código de respuesta SMTP, no su texto.
func (s *SMTPSender) SendVerificationCode(ctx context.Context, to, code string) error {
	if hasLineBreak(to) || hasLineBreak(s.cfg.From) {
		return ErrHeaderInjection
	}
	if !s.cfg.RequireTLS && !isLoopbackHost(s.cfg.Host) {
		return ErrPlaintextRemote
	}
	msg := buildVerificationMessage(s.cfg.From, to, code, s.now())
	return s.send(ctx, to, msg)
}

func (s *SMTPSender) send(ctx context.Context, to string, msg []byte) error {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return stageError("dial", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return stageError("greeting", err)
	}
	defer func() { _ = c.Close() }()

	if ok, _ := c.Extension("STARTTLS"); ok {
		tlsCfg := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}
		if err := c.StartTLS(tlsCfg); err != nil {
			return stageError("starttls", err)
		}
	} else if s.cfg.RequireTLS {
		return ErrSTARTTLSRequired
	}

	if s.cfg.Username != "" {
		// smtp.PlainAuth se niega a mandar la contraseña sin TLS salvo
		// hacia localhost: otra capa de protección además de RequireTLS.
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := c.Auth(auth); err != nil {
			return stageError("auth", err)
		}
	}
	if err := c.Mail(s.cfg.From); err != nil {
		return stageError("mail", err)
	}
	if err := c.Rcpt(to); err != nil {
		return stageError("rcpt", err)
	}
	w, err := c.Data()
	if err != nil {
		return stageError("data", err)
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return stageError("write", err)
	}
	if err := w.Close(); err != nil {
		return stageError("data", err)
	}
	if err := c.Quit(); err != nil {
		return stageError("quit", err)
	}
	return nil
}

// buildVerificationMessage arma un correo de texto plano en UTF-8. Las
// líneas terminan en CRLF, como exige RFC 5322.
func buildVerificationMessage(from, to, code string, now time.Time) []byte {
	minutes := int(domain.CodeTTL.Minutes())
	lines := []string{
		"From: " + from,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("UTF-8", verificationSubject),
		"Date: " + now.Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"",
		"Tu código de verificación de Finanzas-Go es:",
		"",
		"    " + code,
		"",
		fmt.Sprintf("Vence en %d minutos y solo sirve una vez.", minutes),
		"",
		"Si no pediste este código, ignora este correo: nadie puede entrar a tu cuenta sin él.",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

// stageError describe en qué paso falló el envío sin incluir el texto de
// la respuesta del servidor, que puede repetir el destinatario.
func stageError(stage string, err error) error {
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return fmt.Errorf("email: smtp %s: respuesta %d", stage, tpErr.Code)
	}
	return fmt.Errorf("email: smtp %s: %w", stage, err)
}

func hasLineBreak(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
