-- +goose Up
-- Un usuario tiene a lo sumo un código de verificación por propósito
-- (SPEC 02). Reenviar actualiza esa fila con ON CONFLICT; nunca hay dos
-- códigos vivos para el mismo usuario y propósito.
CREATE UNIQUE INDEX ux_email_verifications_user_purpose
    ON email_verifications (user_id, purpose);

-- +goose Down
DROP INDEX IF EXISTS ux_email_verifications_user_purpose;
