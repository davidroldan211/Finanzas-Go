-- +goose Up
-- Una fila por sesión abierta (SPEC 04). Del token solo se guarda su
-- SHA-256. Cerrar una sesión borra la fila: no se conserva historial.
CREATE TABLE sessions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT        NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ NOT NULL,
    expires_at   TIMESTAMPTZ NOT NULL
);

-- Para cerrar todas las sesiones de un usuario.
CREATE INDEX idx_sessions_user_id ON sessions (user_id);

-- +goose Down
DROP TABLE IF EXISTS sessions;
