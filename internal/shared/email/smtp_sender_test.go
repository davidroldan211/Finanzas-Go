package email

import (
	"bufio"
	"context"
	"errors"
	"mime"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP es un servidor SMTP mínimo en 127.0.0.1 para probar el
// adaptador sin red. Con offerSTARTTLS anuncia la extensión (y no la
// implementa: solo sirve para probar que el cliente la pide).
type fakeSMTP struct {
	ln            net.Listener
	offerSTARTTLS bool

	mu       sync.Mutex
	commands []string
	data     string
	done     chan struct{}
}

func startFakeSMTP(t *testing.T, offerSTARTTLS bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	f := &fakeSMTP{ln: ln, offerSTARTTLS: offerSTARTTLS, done: make(chan struct{})}
	t.Cleanup(func() { _ = ln.Close() })
	go f.serve()
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve() {
	defer close(f.done)
	conn, err := f.ln.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }

	reply("220 localhost ESMTP fake")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.mu.Lock()
		f.commands = append(f.commands, line)
		f.mu.Unlock()

		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch verb {
		case "EHLO":
			if f.offerSTARTTLS {
				reply("250-localhost")
				reply("250 STARTTLS")
			} else {
				reply("250-localhost")
				reply("250 PIPELINING")
			}
		case "MAIL", "RCPT":
			reply("250 OK")
		case "DATA":
			reply("354 fin con <CRLF>.<CRLF>")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = b.String()
			f.mu.Unlock()
			reply("250 OK queued")
		case "QUIT":
			reply("221 adiós")
			return
		default:
			reply("502 no implementado")
		}
	}
}

func (f *fakeSMTP) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		t.Fatal("fake SMTP server did not finish")
	}
}

func TestSendVerificationCode_DeliversPlainTextMessage(t *testing.T) {
	srv := startFakeSMTP(t, false)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co"})
	s.now = func() time.Time { return time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC) }

	if err := s.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042"); err != nil {
		t.Fatalf("SendVerificationCode returned error: %v", err)
	}
	srv.wait(t)

	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, want := range []string{"MAIL FROM:<no-responder@ejemplo.co>", "RCPT TO:<ana@ejemplo.co>"} {
		if !containsLine(srv.commands, want) {
			t.Fatalf("expected command %q, got %v", want, srv.commands)
		}
	}
	for _, want := range []string{
		"To: ana@ejemplo.co\r\n",
		"Subject: =?UTF-8?q?",
		"Content-Type: text/plain; charset=UTF-8\r\n",
		"\r\n    042042\r\n",
		"Vence en 15 minutos",
	} {
		if !strings.Contains(srv.data, want) {
			t.Fatalf("expected %q in message, got:\n%s", want, srv.data)
		}
	}
}

func TestSendVerificationCode_RejectsLineBreaksWithoutConnecting(t *testing.T) {
	cases := map[string]SMTPConfig{
		"destinatario": {Host: "127.0.0.1", Port: 1, From: "no-responder@ejemplo.co"},
		"remitente":    {Host: "127.0.0.1", Port: 1, From: "no-responder@ejemplo.co\r\nBcc: otro@ejemplo.co"},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			to := "ana@ejemplo.co"
			if name == "destinatario" {
				to = "ana@ejemplo.co\r\nBcc: otro@ejemplo.co"
			}
			// Port 1 no tiene servidor: si intentara conectar, el error sería
			// de dial, no ErrHeaderInjection.
			err := NewSMTPSender(cfg).SendVerificationCode(context.Background(), to, "042042")
			if !errors.Is(err, ErrHeaderInjection) {
				t.Fatalf("expected ErrHeaderInjection, got %v", err)
			}
		})
	}
}

func TestSendEmailChangedNotice_DeliversFixedText(t *testing.T) {
	srv := startFakeSMTP(t, false)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co"})

	if err := s.SendEmailChangedNotice(context.Background(), "ana@ejemplo.co"); err != nil {
		t.Fatalf("SendEmailChangedNotice returned error: %v", err)
	}
	srv.wait(t)

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !containsLine(srv.commands, "RCPT TO:<ana@ejemplo.co>") {
		t.Fatalf("expected the notice to go to the previous address, got %v", srv.commands)
	}
	header, body, ok := strings.Cut(srv.data, "\r\n\r\n")
	if !ok {
		t.Fatalf("expected headers and body, got:\n%s", srv.data)
	}
	subject := ""
	for _, line := range strings.Split(header, "\r\n") {
		if v, found := strings.CutPrefix(line, "Subject: "); found {
			subject = v
		}
	}
	decoded, err := new(mime.WordDecoder).DecodeHeader(subject)
	if err != nil || decoded != "El correo de tu usuario de Finanzas-Go cambió" {
		t.Fatalf("unexpected subject %q (%v)", decoded, err)
	}
	const want = "El correo de tu usuario de Finanzas-Go cambió. Desde ahora se entra con el correo nuevo.\r\n\r\n" +
		"Si no fuiste tú, alguien más tiene acceso a tu usuario.\r\n"
	if body != want {
		t.Fatalf("unexpected body:\n%q\nwant:\n%q", body, want)
	}
}

func TestSendEmailChangedNotice_SameProtectionsAsCode(t *testing.T) {
	local := SMTPConfig{Host: "127.0.0.1", Port: 1, From: "no-responder@ejemplo.co"}
	err := NewSMTPSender(local).SendEmailChangedNotice(context.Background(), "ana@ejemplo.co\r\nBcc: otro@ejemplo.co")
	if !errors.Is(err, ErrHeaderInjection) {
		t.Fatalf("expected ErrHeaderInjection without connecting, got %v", err)
	}

	remote := SMTPConfig{Host: "smtp.ejemplo.co", Port: 25, From: "no-responder@ejemplo.co"}
	if err := NewSMTPSender(remote).SendEmailChangedNotice(context.Background(), "ana@ejemplo.co"); !errors.Is(err, ErrPlaintextRemote) {
		t.Fatalf("expected ErrPlaintextRemote, got %v", err)
	}

	srv := startFakeSMTP(t, false)
	tls := SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co", RequireTLS: true}
	if err := NewSMTPSender(tls).SendEmailChangedNotice(context.Background(), "ana@ejemplo.co"); !errors.Is(err, ErrSTARTTLSRequired) {
		t.Fatalf("expected ErrSTARTTLSRequired, got %v", err)
	}
}

// deliveredMail envía un correo contra el servidor falso y devuelve el
// destinatario pedido al servidor, el asunto decodificado y el cuerpo.
func deliveredMail(t *testing.T, send func(*SMTPSender) error) (commands []string, subject, body string) {
	t.Helper()
	srv := startFakeSMTP(t, false)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co"})

	if err := send(s); err != nil {
		t.Fatalf("send returned error: %v", err)
	}
	srv.wait(t)

	srv.mu.Lock()
	defer srv.mu.Unlock()
	header, body, ok := strings.Cut(srv.data, "\r\n\r\n")
	if !ok {
		t.Fatalf("expected headers and body, got:\n%s", srv.data)
	}
	encoded := ""
	for _, line := range strings.Split(header, "\r\n") {
		if v, found := strings.CutPrefix(line, "Subject: "); found {
			encoded = v
		}
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(encoded)
	if err != nil {
		t.Fatalf("decode subject %q: %v", encoded, err)
	}
	return srv.commands, subject, body
}

func TestSendPasswordResetCode_DeliversFixedText(t *testing.T) {
	commands, subject, body := deliveredMail(t, func(s *SMTPSender) error {
		return s.SendPasswordResetCode(context.Background(), "ana@ejemplo.co", "042042")
	})

	if !containsLine(commands, "RCPT TO:<ana@ejemplo.co>") {
		t.Fatalf("unexpected recipient, got %v", commands)
	}
	if subject != "Tu código para cambiar la contraseña de Finanzas-Go" {
		t.Fatalf("unexpected subject %q", subject)
	}
	const want = "Tu código para cambiar la contraseña de Finanzas-Go es:\r\n\r\n" +
		"    042042\r\n\r\n" +
		"Vence en 15 minutos y solo sirve una vez.\r\n\r\n" +
		"Si no lo pediste, ignora este correo y no compartas el código con nadie: tu contraseña no cambia.\r\n"
	if body != want {
		t.Fatalf("unexpected body:\n%q\nwant:\n%q", body, want)
	}
}

func TestSendPasswordChangedNotice_DeliversFixedText(t *testing.T) {
	commands, subject, body := deliveredMail(t, func(s *SMTPSender) error {
		return s.SendPasswordChangedNotice(context.Background(), "ana@ejemplo.co")
	})

	if !containsLine(commands, "RCPT TO:<ana@ejemplo.co>") {
		t.Fatalf("unexpected recipient, got %v", commands)
	}
	if subject != "Tu contraseña de Finanzas-Go cambió" {
		t.Fatalf("unexpected subject %q", subject)
	}
	// El texto exacto también asegura que el aviso no lleva ningún código.
	const want = "La contraseña de tu usuario de Finanzas-Go cambió y se cerraron todas las sesiones.\r\n\r\n" +
		"Si no fuiste tú, alguien más tiene acceso a tu correo.\r\n"
	if body != want {
		t.Fatalf("unexpected body:\n%q\nwant:\n%q", body, want)
	}
}

func TestSendPasswordMails_SameProtectionsAsCode(t *testing.T) {
	mails := map[string]func(s *SMTPSender, to string) error{
		"código": func(s *SMTPSender, to string) error {
			return s.SendPasswordResetCode(context.Background(), to, "042042")
		},
		"aviso": func(s *SMTPSender, to string) error {
			return s.SendPasswordChangedNotice(context.Background(), to)
		},
	}
	for name, send := range mails {
		t.Run(name, func(t *testing.T) {
			// Port 1 no tiene servidor: si intentara conectar, el error sería
			// de dial.
			local := SMTPConfig{Host: "127.0.0.1", Port: 1, From: "no-responder@ejemplo.co"}
			err := send(NewSMTPSender(local), "ana@ejemplo.co\r\nBcc: otro@ejemplo.co")
			if !errors.Is(err, ErrHeaderInjection) {
				t.Fatalf("expected ErrHeaderInjection without connecting, got %v", err)
			}

			remote := SMTPConfig{Host: "smtp.ejemplo.co", Port: 25, From: "no-responder@ejemplo.co"}
			if err := send(NewSMTPSender(remote), "ana@ejemplo.co"); !errors.Is(err, ErrPlaintextRemote) {
				t.Fatalf("expected ErrPlaintextRemote, got %v", err)
			}

			srv := startFakeSMTP(t, false)
			tls := SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co", RequireTLS: true}
			if err := send(NewSMTPSender(tls), "ana@ejemplo.co"); !errors.Is(err, ErrSTARTTLSRequired) {
				t.Fatalf("expected ErrSTARTTLSRequired, got %v", err)
			}
		})
	}
}

func TestSendVerificationCode_RequireTLS_FailsWithoutSTARTTLS(t *testing.T) {
	srv := startFakeSMTP(t, false)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co", RequireTLS: true})

	err := s.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042")
	if !errors.Is(err, ErrSTARTTLSRequired) {
		t.Fatalf("expected ErrSTARTTLSRequired, got %v", err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, c := range srv.commands {
		if strings.HasPrefix(strings.ToUpper(c), "MAIL") || strings.HasPrefix(strings.ToUpper(c), "RCPT") {
			t.Fatalf("no command after EHLO expected, got %v", srv.commands)
		}
	}
}

func TestSendVerificationCode_UsesSTARTTLSWhenOffered(t *testing.T) {
	srv := startFakeSMTP(t, true)
	s := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), From: "no-responder@ejemplo.co", RequireTLS: true})

	// El servidor falso responde 502 a STARTTLS: lo que importa es que el
	// cliente lo pidió y no siguió en texto plano.
	if err := s.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042"); err == nil {
		t.Fatal("expected an error when STARTTLS fails")
	}
	srv.wait(t)
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !containsLine(srv.commands, "STARTTLS") || containsPrefix(srv.commands, "MAIL") {
		t.Fatalf("expected STARTTLS and no MAIL, got %v", srv.commands)
	}
}

func TestSendVerificationCode_PlaintextOnlyToLoopback(t *testing.T) {
	for _, host := range []string{"smtp.ejemplo.co", "10.0.0.9"} {
		s := NewSMTPSender(SMTPConfig{Host: host, Port: 25, From: "no-responder@ejemplo.co"})
		if err := s.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042"); !errors.Is(err, ErrPlaintextRemote) {
			t.Fatalf("host %q: expected ErrPlaintextRemote, got %v", host, err)
		}
	}
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		if !isLoopbackHost(host) {
			t.Fatalf("expected %q to be treated as loopback", host)
		}
	}
}

func TestStageError_DropsServerText(t *testing.T) {
	err := stageError("rcpt", &textproto.Error{Code: 550, Msg: "<ana@ejemplo.co> no existe"})
	if strings.Contains(err.Error(), "ana@ejemplo.co") || !strings.Contains(err.Error(), "550") {
		t.Fatalf("expected only the SMTP code, got %q", err.Error())
	}
}

func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

func containsPrefix(lines []string, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(strings.ToUpper(l), prefix) {
			return true
		}
	}
	return false
}
