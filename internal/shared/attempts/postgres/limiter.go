// Package postgres cuenta los intentos en la tabla attempt_counters
// (SPEC 05). Es infraestructura: domain, port y application no la importan.
package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"finanzas-api/internal/shared/attempts"

	"gorm.io/gorm"
)

const (
	// MinKeyBytes es el largo mínimo de la clave del HMAC.
	MinKeyBytes = 32
	// cleanupBatch es cuántas filas vencidas borra cada Take: más de las que
	// crea, así que la tabla se limpia más rápido de lo que crece.
	cleanupBatch = 100
)

// ErrShortKey indica que la clave del HMAC es demasiado corta.
var ErrShortKey = fmt.Errorf("attempts: la clave debe tener al menos %d bytes", MinKeyBytes)

// takeSQL cuenta un intento. Una fila vencida empieza de nuevo; una vigente
// conserva su vencimiento, así que los intentos no alargan la ventana.
const takeSQL = `INSERT INTO attempt_counters (key_hash, count, expires_at) VALUES (@hash, 1, @expires)
ON CONFLICT (key_hash) DO UPDATE SET
	count = CASE WHEN attempt_counters.expires_at <= @now THEN 1 ELSE attempt_counters.count + 1 END,
	expires_at = CASE WHEN attempt_counters.expires_at <= @now THEN EXCLUDED.expires_at ELSE attempt_counters.expires_at END
RETURNING count, expires_at`

// SKIP LOCKED: la limpieza nunca espera a otra petición ni la bloquea.
const cleanupSQL = `DELETE FROM attempt_counters WHERE key_hash IN (
	SELECT key_hash FROM attempt_counters WHERE expires_at <= ? LIMIT ? FOR UPDATE SKIP LOCKED)`

// Limiter implementa el puerto out.AttemptLimiter de cada módulo.
type Limiter struct {
	db   *gorm.DB
	key  []byte
	now  func() time.Time
	logf func(format string, args ...any)
}

// NewLimiter construye el limitador. key es RATE_LIMIT_KEY: sin ella no se
// puede saber qué correos o IPs hay en la tabla.
func NewLimiter(db *gorm.DB, key []byte) (*Limiter, error) {
	if len(key) < MinKeyBytes {
		return nil, ErrShortKey
	}
	return &Limiter{db: db, key: key, now: time.Now, logf: log.Printf}, nil
}

// hashedKey es una clave lista para la base: sin el sujeto.
type hashedKey struct {
	rule attempts.Rule
	hash string
}

// Take cuenta un intento en todas las claves o en ninguna. Si alguna ya
// está en su tope, no cuenta nada y devuelve *attempts.LimitError con la
// espera más larga.
//
// El incremento bloquea cada fila hasta el final de la transacción, así que
// las peticiones simultáneas se cuentan de a una y no superan el tope. Las
// claves se recorren en orden de hash para que dos peticiones no se
// bloqueen entre sí.
func (l *Limiter) Take(ctx context.Context, keys ...attempts.Key) error {
	now := l.now()
	var reached []string

	err := l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var wait time.Duration
		limited := false
		for _, k := range l.sortedHashes(keys) {
			var row struct {
				Count     int
				ExpiresAt time.Time
			}
			err := tx.Raw(takeSQL, map[string]any{"hash": k.hash, "expires": now.Add(k.rule.Window), "now": now}).Scan(&row).Error
			if err != nil {
				return err
			}
			switch {
			case row.Count > k.rule.Max:
				limited = true
				wait = max(wait, row.ExpiresAt.Sub(now))
			case row.Count == k.rule.Max:
				reached = append(reached, k.rule.Name)
			}
		}
		if limited {
			return &attempts.LimitError{RetryAfter: wait} // revierte todo
		}
		return nil
	})

	var limit *attempts.LimitError
	if errors.As(err, &limit) {
		return limit
	}
	if err != nil {
		return fmt.Errorf("attempts: take: %w", err)
	}

	for _, rule := range reached {
		// Solo el nombre de la regla: el sujeto es un dato personal (C7).
		l.logf("attempts: se alcanzó el tope de la regla %s", rule)
	}
	l.cleanup(ctx, now)
	return nil
}

// GiveBack devuelve un intento que resultó correcto. Va una clave a la vez,
// sin transacción: nunca retiene dos filas.
func (l *Limiter) GiveBack(ctx context.Context, keys ...attempts.Key) error {
	now := l.now()
	for _, k := range l.sortedHashes(keys) {
		err := l.db.WithContext(ctx).Exec(
			"UPDATE attempt_counters SET count = count - 1 WHERE key_hash = ? AND count > 0 AND expires_at > ?", k.hash, now).Error
		if err != nil {
			return fmt.Errorf("attempts: give back: %w", err)
		}
	}
	return nil
}

// Reset borra el contador de una clave.
func (l *Limiter) Reset(ctx context.Context, key attempts.Key) error {
	err := l.db.WithContext(ctx).Exec("DELETE FROM attempt_counters WHERE key_hash = ?", l.hash(key)).Error
	if err != nil {
		return fmt.Errorf("attempts: reset: %w", err)
	}
	return nil
}

// cleanup borra algunas filas vencidas. Si falla, la acción sigue: las
// vencidas no cuentan y otra petición las borrará.
func (l *Limiter) cleanup(ctx context.Context, now time.Time) {
	if err := l.db.WithContext(ctx).Exec(cleanupSQL, now, cleanupBatch).Error; err != nil {
		l.logf("attempts: no se pudieron borrar los contadores vencidos: %v", err)
	}
}

func (l *Limiter) sortedHashes(keys []attempts.Key) []hashedKey {
	hashed := make([]hashedKey, 0, len(keys))
	for _, k := range keys {
		hashed = append(hashed, hashedKey{rule: k.Rule, hash: l.hash(k)})
	}
	slices.SortFunc(hashed, func(a, b hashedKey) int { return strings.Compare(a.hash, b.hash) })
	return hashed
}

// hash es hex(HMAC-SHA256(clave, regla || 0x00 || sujeto)). Incluir la
// regla separa los contadores de un mismo sujeto.
func (l *Limiter) hash(k attempts.Key) string {
	mac := hmac.New(sha256.New, l.key)
	mac.Write([]byte(k.Rule.Name + "\x00" + k.Subject))
	return hex.EncodeToString(mac.Sum(nil))
}
