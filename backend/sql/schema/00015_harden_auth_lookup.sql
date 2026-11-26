-- +goose Up

-- Lock down search_path and run auth_lookup_user_by_email with definer
-- privileges, so the email lookup at sign-in does not depend on the caller's
-- search_path or table privileges. The row-level security bypass stays bound
-- to the call and ends with it.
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

-- +goose Down

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION auth_lookup_user_by_email(p_email TEXT)
RETURNS SETOF users
LANGUAGE sql STABLE
SET app.bypass_rls = 'on'
AS $$
    SELECT * FROM users WHERE email = p_email LIMIT 1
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
