package email

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type blockingSender struct {
	release chan struct{}
	err     error
	called  chan struct{}
}

func (b *blockingSender) SendVerificationCode(ctx context.Context, to, code string) error {
	close(b.called)
	<-b.release
	return b.err
}

// SendEmailChangedNotice se comporta igual: las pruebas usan un método u otro.
func (b *blockingSender) SendEmailChangedNotice(ctx context.Context, to string) error {
	return b.SendVerificationCode(ctx, to, "")
}

type captureLog struct {
	mu    sync.Mutex
	lines []string
}

func (c *captureLog) logf(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, fmt.Sprintf(format, args...))
}

func TestAsyncSender_ReturnsBeforeSendFinishes(t *testing.T) {
	inner := &blockingSender{release: make(chan struct{}), called: make(chan struct{})}
	a := NewAsyncSender(inner, time.Second)
	a.logf = (&captureLog{}).logf

	start := time.Now()
	if err := a.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("SendVerificationCode blocked for %v", elapsed)
	}
	<-inner.called
	close(inner.release)
	a.Wait()
}

func TestAsyncSender_LogsErrorWithoutRecipientOrCode(t *testing.T) {
	inner := &blockingSender{
		release: make(chan struct{}),
		called:  make(chan struct{}),
		err:     errors.New("rechazado: <ana@ejemplo.co> con código 042042"),
	}
	logs := &captureLog{}
	a := NewAsyncSender(inner, time.Second)
	a.logf = logs.logf

	_ = a.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042")
	close(inner.release)
	a.Wait()

	logs.mu.Lock()
	defer logs.mu.Unlock()
	if len(logs.lines) != 1 {
		t.Fatalf("expected one log line, got %v", logs.lines)
	}
	if strings.Contains(logs.lines[0], "ana@ejemplo.co") || strings.Contains(logs.lines[0], "042042") {
		t.Fatalf("log leaked recipient or code: %q", logs.lines[0])
	}
}

func TestAsyncSender_UsesItsOwnTimeoutNotTheRequestContext(t *testing.T) {
	var gotDeadline bool
	var gotErr error
	done := make(chan struct{})
	inner := senderFunc(func(ctx context.Context, to, code string) error {
		_, gotDeadline = ctx.Deadline()
		gotErr = ctx.Err()
		close(done)
		return nil
	})
	a := NewAsyncSender(inner, time.Second)

	reqCtx, cancel := context.WithCancel(context.Background())
	cancel() // la petición HTTP ya terminó
	_ = a.SendVerificationCode(reqCtx, "ana@ejemplo.co", "042042")
	<-done
	a.Wait()

	if !gotDeadline || gotErr != nil {
		t.Fatalf("expected a live context with its own deadline, got deadline=%v err=%v", gotDeadline, gotErr)
	}
}

func TestAsyncSender_RecoversFromPanic(t *testing.T) {
	logs := &captureLog{}
	a := NewAsyncSender(senderFunc(func(ctx context.Context, to, code string) error { panic("boom") }), time.Second)
	a.logf = logs.logf

	_ = a.SendVerificationCode(context.Background(), "ana@ejemplo.co", "042042")
	a.Wait()

	if len(logs.lines) != 1 || strings.Contains(logs.lines[0], "042042") {
		t.Fatalf("expected one log line without the code, got %v", logs.lines)
	}
}

type senderFunc func(ctx context.Context, to, code string) error

func (f senderFunc) SendVerificationCode(ctx context.Context, to, code string) error {
	return f(ctx, to, code)
}

func (f senderFunc) SendEmailChangedNotice(ctx context.Context, to string) error {
	return f(ctx, to, "")
}

func TestAsyncSender_Notice_ReturnsBeforeSendAndLogsWithoutRecipient(t *testing.T) {
	inner := &blockingSender{
		release: make(chan struct{}),
		called:  make(chan struct{}),
		err:     errors.New("rechazado: <ana@ejemplo.co>"),
	}
	logs := &captureLog{}
	a := NewAsyncSender(inner, time.Second)
	a.logf = logs.logf

	// inner sigue bloqueado: si el aviso esperara el envío, no volvería.
	if err := a.SendEmailChangedNotice(context.Background(), "ana@ejemplo.co"); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	<-inner.called
	close(inner.release)
	a.Wait()

	logs.mu.Lock()
	defer logs.mu.Unlock()
	if len(logs.lines) != 1 || !strings.Contains(logs.lines[0], "aviso de cambio de correo") {
		t.Fatalf("expected one log line about the notice, got %v", logs.lines)
	}
	if strings.Contains(logs.lines[0], "ana@ejemplo.co") {
		t.Fatalf("log leaked the recipient: %q", logs.lines[0])
	}
}
