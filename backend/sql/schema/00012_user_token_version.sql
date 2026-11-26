-- +goose Up

-- Every issued token carries the account's token_version. Bumping it (on a
-- password reset, role change or suspension) invalidates every token issued
-- before, without waiting for them to expire.
ALTER TABLE users ADD COLUMN IF NOT EXISTS token_version INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE users DROP COLUMN IF EXISTS token_version;
