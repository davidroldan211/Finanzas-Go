-- +goose Up
-- Intentos contados por clave (SPEC 05). key_hash es un HMAC: la tabla no
-- contiene correos, IPs ni IDs legibles. La ventana es fija y termina en
-- expires_at; una fila vencida se reutiliza desde cero.
CREATE TABLE attempt_counters (
    key_hash   TEXT PRIMARY KEY,
    count      INT         NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

-- Para borrar de a poco las filas vencidas.
CREATE INDEX idx_attempt_counters_expires_at ON attempt_counters (expires_at);

-- +goose Down
DROP TABLE IF EXISTS attempt_counters;
