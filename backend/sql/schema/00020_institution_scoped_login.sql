-- +goose Up

-- Accounts belong to one institution, and so does their email: the same
-- address may hold independent accounts at two institutions (a student who
-- transfers, a parent or teacher at two schools), but is unique within each.
-- Signing in names the institution, and the lookup never leaves it.

-- 1. Emails are unique per institution, compared case-insensitively. The global
-- constraint goes first, so normalizing cannot collide across institutions.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_email_key;

UPDATE users SET email = LOWER(TRIM(email)) WHERE email <> LOWER(TRIM(email));

-- The target of ON CONFLICT (institution_id, email); its index replaces idx_users_institution_email
ALTER TABLE users
    ADD CONSTRAINT uq_users_institution_email UNIQUE (institution_id, email);
DROP INDEX IF EXISTS idx_users_institution_email;

-- What the sign-in lookup searches by
CREATE UNIQUE INDEX IF NOT EXISTS uq_users_institution_lower_email
    ON users (institution_id, LOWER(email));

-- 2. The sign-in lookup, bound to the institution being signed in to. As in
-- 00015: definer rights, a fixed search_path, and a row-level security bypass
-- that ends with the call.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION auth_lookup_user_by_institution_email(
    p_institution_id INTEGER,
    p_email TEXT
)
RETURNS SETOF users
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = public, pg_temp
SET app.bypass_rls = 'on'
AS $$
    SELECT * FROM public.users
    WHERE institution_id = p_institution_id
      AND LOWER(email) = LOWER(TRIM(p_email))
    LIMIT 1
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION auth_lookup_user_by_institution_email(INTEGER, TEXT) FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        GRANT EXECUTE ON FUNCTION auth_lookup_user_by_institution_email(INTEGER, TEXT) TO crm_app;
    END IF;
END $$;
-- +goose StatementEnd

-- 3. No code path may look an account up without naming its institution
DROP FUNCTION IF EXISTS auth_lookup_user_by_email(TEXT);

-- +goose Down

-- Restoring the global constraint fails while any email has accounts at two
-- institutions; those accounts must be resolved by hand first.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION auth_lookup_user_by_email(p_email TEXT)
RETURNS SETOF users
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = public, pg_temp
SET app.bypass_rls = 'on'
AS $$
    SELECT * FROM public.users WHERE email = p_email LIMIT 1
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION auth_lookup_user_by_email(TEXT) FROM PUBLIC;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        GRANT EXECUTE ON FUNCTION auth_lookup_user_by_email(TEXT) TO crm_app;
    END IF;
END $$;
-- +goose StatementEnd

DROP FUNCTION IF EXISTS auth_lookup_user_by_institution_email(INTEGER, TEXT);

DROP INDEX IF EXISTS uq_users_institution_lower_email;
CREATE INDEX IF NOT EXISTS idx_users_institution_email ON users(institution_id, email);
ALTER TABLE users DROP CONSTRAINT IF EXISTS uq_users_institution_email;
ALTER TABLE users ADD CONSTRAINT users_email_key UNIQUE (email);
