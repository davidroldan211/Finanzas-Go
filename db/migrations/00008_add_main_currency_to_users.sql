-- +goose Up
-- Moneda principal del usuario (SPEC 07). La base comprueba solo la forma del
-- código ISO 4217; la lista de monedas admitidas vive en internal/shared/money.
ALTER TABLE users
    ADD COLUMN main_currency VARCHAR(3) NOT NULL DEFAULT 'COP'
    CONSTRAINT ck_users_main_currency CHECK (main_currency ~ '^[A-Z]{3}$');

-- +goose Down
ALTER TABLE users DROP COLUMN IF EXISTS main_currency;
