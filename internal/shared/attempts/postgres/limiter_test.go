package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"finanzas-api/internal/shared/attempts"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// fakeDriver sustituye a Postgres: cada INSERT responde con counts en orden
// y todo queda registrado en log.
type fakeDriver struct {
	counts  []int64
	expires time.Time
	err     error // falla de los INSERT
	execErr error // falla de UPDATE y DELETE

	log    []string // insert, update, delete, commit, rollback
	hashes []string // key_hash de cada INSERT
}

func (d *fakeDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d *fakeDriver) Driver() driver.Driver                        { return nil }
func (d *fakeDriver) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *fakeDriver) Close() error              { return nil }
func (d *fakeDriver) Begin() (driver.Tx, error) { return d, nil }
func (d *fakeDriver) Commit() error             { d.log = append(d.log, "commit"); return nil }
func (d *fakeDriver) Rollback() error           { d.log = append(d.log, "rollback"); return nil }

func (d *fakeDriver) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	d.log = append(d.log, strings.ToLower(strings.Fields(query)[0]))
	return driver.RowsAffected(1), d.execErr
}

func (d *fakeDriver) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	d.log = append(d.log, "insert")
	d.hashes = append(d.hashes, fmt.Sprint(args[0].Value))
	if d.err != nil {
		return nil, d.err
	}
	n := d.counts[0]
	d.counts = d.counts[1:]
	return &oneRow{values: []driver.Value{n, d.expires}}, nil
}

type oneRow struct{ values []driver.Value }

func (r *oneRow) Columns() []string { return []string{"count", "expires_at"} }
func (r *oneRow) Close() error      { return nil }
func (r *oneRow) Next(dest []driver.Value) error {
	if r.values == nil {
		return io.EOF
	}
	copy(dest, r.values)
	r.values = nil
	return nil
}

var (
	ctx     = context.Background()
	t0      = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	hmacKey = []byte(strings.Repeat("k", MinKeyBytes))
	subject = []string{"ana@ejemplo.co", "203.0.113.7"}
	keys    = []attempts.Key{attempts.LoginEmailIP.For(subject...), attempts.LoginEmail.For(subject[0]), attempts.LoginIP.For(subject[1])}
)

func newLimiter(t *testing.T, d *fakeDriver) (*Limiter, *[]string) {
	t.Helper()
	conn := sql.OpenDB(d)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		SkipDefaultTransaction: true, DisableAutomaticPing: true, Logger: logger.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLimiter(db, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	lines := &[]string{}
	l.now = func() time.Time { return t0 }
	l.logf = func(format string, args ...any) { *lines = append(*lines, fmt.Sprintf(format, args...)) }
	return l, lines
}

func TestNewLimiter_RejectsShortKey(t *testing.T) {
	if _, err := NewLimiter(nil, hmacKey[:MinKeyBytes-1]); !errors.Is(err, ErrShortKey) {
		t.Fatalf("expected ErrShortKey, got %v", err)
	}
}

func TestHash_DependsOnRuleSubjectAndKey(t *testing.T) {
	l := &Limiter{key: hmacKey}
	other := &Limiter{key: []byte(strings.Repeat("x", MinKeyBytes))}
	base := l.hash(attempts.LoginEmail.For(subject[0]))

	if base != l.hash(attempts.LoginEmail.For(subject[0])) {
		t.Fatal("hash must be stable")
	}
	for name, h := range map[string]string{
		"otra regla":  l.hash(attempts.CodeRequestAccount.For(subject[0])),
		"otro sujeto": l.hash(attempts.LoginEmail.For("bea@ejemplo.co")),
		"otra clave":  other.hash(attempts.LoginEmail.For(subject[0])),
	} {
		if h == base {
			t.Errorf("%s: expected a different hash", name)
		}
	}
	if strings.Contains(base, "ana") || len(base) != 64 {
		t.Fatalf("expected a hex HMAC without the subject, got %q", base)
	}
}

func TestTake_UnderTheLimit_CommitsInHashOrderAndCleansUp(t *testing.T) {
	d := &fakeDriver{counts: []int64{1, 1, 1}, expires: t0.Add(time.Minute)}
	l, lines := newLimiter(t, d)

	if err := l.Take(ctx, keys...); err != nil {
		t.Fatalf("Take returned error: %v", err)
	}

	if got := strings.Join(d.log, ","); got != "insert,insert,insert,commit,delete" {
		t.Fatalf("unexpected statements: %s", got)
	}
	if !slices.IsSorted(d.hashes) || len(d.hashes) != 3 {
		t.Fatalf("expected the three keys in hash order, got %v", d.hashes)
	}
	if len(*lines) != 0 {
		t.Fatalf("expected no log lines, got %v", *lines)
	}
}

func TestTake_OverTheLimit_RollsBackAndReturnsTheWait(t *testing.T) {
	// 1000 supera cualquier regla; las otras dos claves tienen cupo.
	d := &fakeDriver{counts: []int64{1, 1000, 1}, expires: t0.Add(12 * time.Minute)}
	l, lines := newLimiter(t, d)

	err := l.Take(ctx, keys...)

	var limit *attempts.LimitError
	if !errors.As(err, &limit) || limit.RetryAfter != 12*time.Minute {
		t.Fatalf("expected a LimitError of 12m, got %v", err)
	}
	if got := strings.Join(d.log, ","); got != "insert,insert,insert,rollback" {
		t.Fatalf("expected everything to be rolled back, got %s", got)
	}
	if len(*lines) != 0 {
		t.Fatalf("a rejection must not log, got %v", *lines)
	}
}

func TestTake_LogsOnlyTheRuleWhenTheLimitIsReached(t *testing.T) {
	for count, want := range map[int64]int{4: 0, 5: 1} {
		d := &fakeDriver{counts: []int64{count}, expires: t0.Add(time.Minute)}
		l, lines := newLimiter(t, d)
		key := attempts.LoginEmailIP.For(subject...)

		if err := l.Take(ctx, key); err != nil {
			t.Fatalf("count=%d: unexpected error %v", count, err)
		}
		if len(*lines) != want {
			t.Fatalf("count=%d: expected %d lines, got %v", count, want, *lines)
		}
		for _, line := range *lines {
			if !strings.Contains(line, "login.email_ip") {
				t.Fatalf("expected the rule name, got %q", line)
			}
			for _, secret := range append(subject, l.hash(key)) {
				if strings.Contains(line, secret) {
					t.Fatalf("log leaked %q: %q", secret, line)
				}
			}
		}
	}
}

func TestTake_InfraError_IsNotALimit(t *testing.T) {
	boom := errors.New("db down")
	l, _ := newLimiter(t, &fakeDriver{err: boom})
	err := l.Take(ctx, keys...)
	var limit *attempts.LimitError
	if !errors.Is(err, boom) || errors.As(err, &limit) {
		t.Fatalf("expected the infra error, got %v", err)
	}
}

func TestTake_CleanupFails_StillCounts(t *testing.T) {
	d := &fakeDriver{counts: []int64{1}, expires: t0.Add(time.Minute), execErr: errors.New("db down")}
	l, lines := newLimiter(t, d)
	if err := l.Take(ctx, keys[0]); err != nil {
		t.Fatalf("expected the attempt to be counted, got %v", err)
	}
	if len(*lines) != 1 {
		t.Fatalf("expected one line about the cleanup, got %v", *lines)
	}
}

func TestGiveBackAndReset(t *testing.T) {
	d := &fakeDriver{}
	l, _ := newLimiter(t, d)
	if err := l.GiveBack(ctx, keys[1], keys[2]); err != nil {
		t.Fatalf("GiveBack returned error: %v", err)
	}
	if err := l.Reset(ctx, keys[0]); err != nil {
		t.Fatalf("Reset returned error: %v", err)
	}
	if got := strings.Join(d.log, ","); got != "update,update,delete" {
		t.Fatalf("unexpected statements: %s", got)
	}

	boom := errors.New("db down")
	l, _ = newLimiter(t, &fakeDriver{execErr: boom})
	if err := l.GiveBack(ctx, keys[0]); !errors.Is(err, boom) {
		t.Fatalf("GiveBack: expected the infra error, got %v", err)
	}
	if err := l.Reset(ctx, keys[0]); !errors.Is(err, boom) {
		t.Fatalf("Reset: expected the infra error, got %v", err)
	}
}
