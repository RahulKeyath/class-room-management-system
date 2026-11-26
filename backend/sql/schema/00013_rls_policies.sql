-- +goose Up

-- Row-level security: defense in depth under the institution_id filters every
-- query already carries. A connection only sees the rows of the institution
-- named by the session setting app.current_institution_id, which the API sets
-- from the signed-in token whenever it takes a connection from its pool (see
-- internal/tenant). With no institution set, tenant tables are empty, so a
-- code path that forgets to name one fails closed.
--
-- Startup seeding and migrations, which work across institutions, set
-- app.bypass_rls = 'on'; request handlers never do.
--
-- Superusers and roles with BYPASSRLS skip these policies entirely, and so does
-- crm_user, the superuser docker-compose creates. For the policies to bind,
-- the API must connect as a role without those attributes, such as crm_app
-- below (see README, "Database roles"). Migrations keep running as the owner.

-- 1. Policy helpers. Inlined by the planner, so the institution comparison can use indexes.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_rls_bypass() RETURNS BOOLEAN
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(current_setting('app.bypass_rls', true), '') = 'on'
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_current_institution_id() RETURNS INTEGER
LANGUAGE sql STABLE AS $$
    SELECT NULLIF(current_setting('app.current_institution_id', true), '')::INTEGER
$$;
-- +goose StatementEnd

-- 2. Signing in looks an account up by email before its institution is known.
-- The bypass is bound to this one function call and ends with it.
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

-- 3. Tables with their own institution_id.
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'roles', 'departments', 'users', 'academic_terms', 'grades', 'classes',
        'students', 'guardians', 'courses', 'staff_profiles', 'course_assignments',
        'timetable_periods', 'timetable_slots', 'attendance_records',
        'assessments', 'assessment_results'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I
                USING (app_rls_bypass() OR institution_id = app_current_institution_id())
                WITH CHECK (app_rls_bypass() OR institution_id = app_current_institution_id())',
            t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- 4. Junction tables follow the row they hang off.
ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON role_permissions;
CREATE POLICY tenant_isolation ON role_permissions
    USING (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM roles r
        WHERE r.id = role_permissions.role_id AND r.institution_id = app_current_institution_id()))
    WITH CHECK (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM roles r
        WHERE r.id = role_permissions.role_id AND r.institution_id = app_current_institution_id()));

ALTER TABLE student_guardians ENABLE ROW LEVEL SECURITY;
ALTER TABLE student_guardians FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON student_guardians;
CREATE POLICY tenant_isolation ON student_guardians
    USING (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM students s
        WHERE s.id = student_guardians.student_id AND s.institution_id = app_current_institution_id()))
    WITH CHECK (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM students s
        WHERE s.id = student_guardians.student_id AND s.institution_id = app_current_institution_id()));

ALTER TABLE class_enrolments ENABLE ROW LEVEL SECURITY;
ALTER TABLE class_enrolments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON class_enrolments;
CREATE POLICY tenant_isolation ON class_enrolments
    USING (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM classes c
        WHERE c.id = class_enrolments.class_id AND c.institution_id = app_current_institution_id()))
    WITH CHECK (app_rls_bypass() OR EXISTS (
        SELECT 1 FROM classes c
        WHERE c.id = class_enrolments.class_id AND c.institution_id = app_current_institution_id()));

-- 5. crm_app: the role the API should connect as. Created without LOGIN so no
-- password lives in this file; an operator enables it (README, "Database roles").
-- Where the migrating role may not create roles, this is skipped with a notice.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        CREATE ROLE crm_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS;
    END IF;
EXCEPTION WHEN insufficient_privilege THEN
    RAISE NOTICE 'crm_app was not created (%); create it and grant its privileges by hand', SQLERRM;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        EXECUTE format('GRANT CONNECT ON DATABASE %I TO crm_app', current_database());
        EXECUTE format('GRANT USAGE ON SCHEMA %I TO crm_app', current_schema());
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %I TO crm_app', current_schema());
        EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO crm_app', current_schema());
        EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO crm_app', current_schema());
        EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT USAGE, SELECT ON SEQUENCES TO crm_app', current_schema());
        -- Migration bookkeeping is the owner's alone
        IF to_regclass('goose_db_version') IS NOT NULL THEN
            REVOKE ALL ON goose_db_version FROM crm_app;
        END IF;
        GRANT EXECUTE ON FUNCTION auth_lookup_user_by_email(TEXT) TO crm_app;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'roles', 'departments', 'users', 'academic_terms', 'grades', 'classes',
        'students', 'guardians', 'courses', 'staff_profiles', 'course_assignments',
        'timetable_periods', 'timetable_slots', 'attendance_records',
        'assessments', 'assessment_results',
        'role_permissions', 'student_guardians', 'class_enrolments'
    ] LOOP
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format('ALTER TABLE %I NO FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I DISABLE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The role is cluster-wide and may serve other databases, so it stays; only
-- this database's grants go.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I REVOKE ALL ON TABLES FROM crm_app', current_schema());
        EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I REVOKE ALL ON SEQUENCES FROM crm_app', current_schema());
        EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM crm_app', current_schema());
        EXECUTE format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA %I FROM crm_app', current_schema());
        EXECUTE format('REVOKE USAGE ON SCHEMA %I FROM crm_app', current_schema());
        EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM crm_app', current_database());
    END IF;
END $$;
-- +goose StatementEnd

DROP FUNCTION IF EXISTS auth_lookup_user_by_email(TEXT);
DROP FUNCTION IF EXISTS app_current_institution_id();
DROP FUNCTION IF EXISTS app_rls_bypass();
