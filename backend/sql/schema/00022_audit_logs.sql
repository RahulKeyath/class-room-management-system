-- +goose Up

-- The audit trail: an append-only record of who did what in an institution,
-- from sign-ins and refused requests to every committed change of its records.
--
-- It grows without bound, so it is partitioned by month. Monthly partitions are
-- made ahead of time (here, then daily by the API as the schema owner, see
-- internal/audit/maintenance.go), and a default partition catches anything that
-- outruns them, so a write never fails at a month boundary. Expired months are
-- dropped whole, which leaves nothing for VACUUM to clean up.
--
-- Rows are never changed: crm_app may only read and add them, and a trigger
-- refuses every UPDATE, DELETE and TRUNCATE, whoever runs it. The one exception
-- is PostgreSQL's own referential actions: deleting an institution removes its
-- trail, and deleting an account clears actor_user_id (and nothing else).

CREATE TABLE audit_logs (
    id               BIGINT GENERATED ALWAYS AS IDENTITY,
    institution_id   INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    category         VARCHAR(32) NOT NULL,
    action           VARCHAR(80) NOT NULL,
    outcome          VARCHAR(16) NOT NULL CHECK (outcome IN ('success', 'failure', 'denied')),
    severity         VARCHAR(16) NOT NULL DEFAULT 'info' CHECK (severity IN ('info', 'warning', 'critical')),
    actor_user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    actor_role_id    INTEGER,
    actor_role_slug  VARCHAR(50) NOT NULL DEFAULT '',
    actor_identifier VARCHAR(255) NOT NULL DEFAULT '',
    resource_type    VARCHAR(50) NOT NULL DEFAULT '',
    resource_id      VARCHAR(64) NOT NULL DEFAULT '',
    resource_label   VARCHAR(200) NOT NULL DEFAULT '',
    summary          TEXT NOT NULL,
    changes          JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata         JSONB NOT NULL DEFAULT '{}'::jsonb,
    request_id       VARCHAR(64) NOT NULL DEFAULT '',
    ip_address       VARCHAR(45) NOT NULL DEFAULT '',
    user_agent       VARCHAR(255) NOT NULL DEFAULT '',
    PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

-- Every read is one institution's, newest first, so each index leads with the
-- institution and ends in the (created_at, id) order pages are cut on.
-- Indexes made on the parent are made on every partition, present and future.
CREATE INDEX idx_audit_logs_inst_time
    ON audit_logs (institution_id, created_at DESC, id DESC);
CREATE INDEX idx_audit_logs_inst_category
    ON audit_logs (institution_id, category, created_at DESC, id DESC);
CREATE INDEX idx_audit_logs_inst_action
    ON audit_logs (institution_id, action, created_at DESC, id DESC);
CREATE INDEX idx_audit_logs_inst_outcome
    ON audit_logs (institution_id, outcome, created_at DESC, id DESC);
CREATE INDEX idx_audit_logs_inst_actor
    ON audit_logs (institution_id, actor_user_id, created_at DESC, id DESC)
    WHERE actor_user_id IS NOT NULL;
CREATE INDEX idx_audit_logs_inst_resource
    ON audit_logs (institution_id, resource_type, resource_id, created_at DESC, id DESC)
    WHERE resource_id <> '';
CREATE INDEX idx_audit_logs_inst_request
    ON audit_logs (institution_id, request_id)
    WHERE request_id <> '';

-- Makes the partition for the (UTC) month p_month falls in, unless it exists.
-- Returns 'created', 'exists', or 'blocked' when rows of that month already sit
-- in the default partition (PostgreSQL refuses the partition then; the month
-- keeps writing to the default, which loses nothing).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_ensure_month_partition(p_month DATE)
RETURNS TEXT
LANGUAGE plpgsql AS $$
DECLARE
    v_start DATE := date_trunc('month', p_month)::DATE;
    v_end   DATE := (date_trunc('month', p_month) + INTERVAL '1 month')::DATE;
    v_from  TIMESTAMPTZ := v_start::TIMESTAMP AT TIME ZONE 'UTC';
    v_to    TIMESTAMPTZ := v_end::TIMESTAMP AT TIME ZONE 'UTC';
    v_name  TEXT := 'audit_logs_' || to_char(v_start, 'YYYY_MM');
    v_held  BOOLEAN := FALSE;
BEGIN
    IF to_regclass(v_name) IS NOT NULL THEN
        RETURN 'exists';
    END IF;
    IF to_regclass('audit_logs_default') IS NOT NULL THEN
        EXECUTE 'SELECT EXISTS (SELECT 1 FROM audit_logs_default WHERE created_at >= $1 AND created_at < $2)'
            INTO v_held USING v_from, v_to;
    END IF;
    IF v_held THEN
        RAISE NOTICE 'audit_logs_default holds rows of %; % was not created', to_char(v_start, 'YYYY-MM'), v_name;
        RETURN 'blocked';
    END IF;
    -- Bounds are spelled in UTC, so they do not depend on the session's time zone
    EXECUTE format('CREATE TABLE %I PARTITION OF audit_logs FOR VALUES FROM (%L) TO (%L)',
                   v_name, to_char(v_start, 'YYYY-MM-DD') || ' 00:00:00+00', to_char(v_end, 'YYYY-MM-DD') || ' 00:00:00+00');
    -- Partitions are read and written through audit_logs, whose grants and
    -- row-level security apply; nothing reaches one directly
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        EXECUTE format('REVOKE ALL ON %I FROM crm_app', v_name);
    END IF;
    RETURN 'created';
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION audit_ensure_month_partition(DATE) FROM PUBLIC;

-- Drops every monthly partition that ends on or before p_cutoff, returning
-- their names. Dropping a whole month deletes no rows, so no trigger fires.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_drop_partitions_before(p_cutoff DATE)
RETURNS SETOF TEXT
LANGUAGE plpgsql AS $$
DECLARE
    r RECORD;
BEGIN
    FOR r IN
        SELECT c.relname
        FROM pg_inherits i
        JOIN pg_class c ON c.oid = i.inhrelid
        WHERE i.inhparent = 'audit_logs'::regclass
          AND c.relname ~ '^audit_logs_[0-9]{4}_[0-9]{2}$'
        ORDER BY c.relname
    LOOP
        IF (to_date(substr(r.relname, 12), 'YYYY_MM') + INTERVAL '1 month')::DATE <= p_cutoff THEN
            EXECUTE format('ALTER TABLE audit_logs DETACH PARTITION %I', r.relname);
            EXECUTE format('DROP TABLE %I', r.relname);
            RETURN NEXT r.relname;
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION audit_drop_partitions_before(DATE) FROM PUBLIC;

-- Last month through six months ahead, then the default partition
SELECT audit_ensure_month_partition(
    (date_trunc('month', NOW() AT TIME ZONE 'UTC') + make_interval(months => m))::DATE)
FROM generate_series(-1, 6) AS m;
CREATE TABLE audit_logs_default PARTITION OF audit_logs DEFAULT;

-- Append-only. Referential actions run as statements nested in a trigger
-- (depth > 1): an institution's removal may delete its rows, and an account's
-- removal may clear actor_user_id. Nothing else gets through.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_audit_log_mutation() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_LEVEL = 'ROW' AND pg_trigger_depth() > 1 THEN
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
        IF TG_OP = 'UPDATE' AND NEW.actor_user_id IS NULL
           AND to_jsonb(NEW) - 'actor_user_id' = to_jsonb(OLD) - 'actor_user_id' THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'audit_logs is append-only; updates and deletes are prohibited'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_logs_no_update_delete
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION prevent_audit_log_mutation();

CREATE TRIGGER audit_logs_no_truncate
    BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION prevent_audit_log_mutation();

-- Row-level security, as on every tenant table (00013)
ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON audit_logs
    USING (app_rls_bypass() OR institution_id = app_current_institution_id())
    WITH CHECK (app_rls_bypass() OR institution_id = app_current_institution_id());

-- crm_app reads and adds rows, nothing more. The schema's default privileges
-- (00013) would also give it UPDATE and DELETE, so those are taken back.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        REVOKE ALL ON audit_logs FROM crm_app;
        GRANT SELECT, INSERT ON audit_logs TO crm_app;
        GRANT USAGE, SELECT ON SEQUENCE audit_logs_id_seq TO crm_app;
        REVOKE ALL ON audit_logs_default FROM crm_app;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS audit_logs CASCADE;
DROP FUNCTION IF EXISTS prevent_audit_log_mutation();
DROP FUNCTION IF EXISTS audit_drop_partitions_before(DATE);
DROP FUNCTION IF EXISTS audit_ensure_month_partition(DATE);
