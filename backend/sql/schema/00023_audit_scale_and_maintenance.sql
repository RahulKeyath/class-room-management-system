-- +goose Up

-- Audit trail at scale: indexes for its free-text search and its critical
-- events, and partition maintenance that never leaves rows stranded in the
-- default partition (see internal/audit/maintenance.go).

-- 00014 enabled pg_trgm already; repeated so this migration stands alone
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- One trigram index over every text field the console searches, rather than
-- one per field. Made on the parent, so every partition has it. Concatenated
-- with || (immutable) rather than concat() (stable, which an index refuses);
-- all five columns are NOT NULL, so no part ever nulls the whole.
CREATE INDEX IF NOT EXISTS idx_audit_logs_search_trgm
    ON audit_logs USING gin (
        (summary || ' ' || action || ' ' || resource_label || ' ' || actor_identifier || ' ' || request_id) gin_trgm_ops
    );

-- Critical events, newest first, without reading past everything else
CREATE INDEX IF NOT EXISTS idx_audit_logs_inst_critical
    ON audit_logs (institution_id, created_at DESC, id DESC)
    WHERE severity = 'critical';

-- Searching the trail by an actor's email, as 00014 does by name
CREATE INDEX IF NOT EXISTS idx_users_email_trgm
    ON users USING gin (email gin_trgm_ops);

-- The monthly partitions that ended on or before p_cutoff, and whether each
-- is part-way through a concurrent detach (to be finished, not restarted).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_list_expired_partitions(p_cutoff DATE)
RETURNS TABLE(partition_name TEXT, detach_pending BOOLEAN)
LANGUAGE sql STABLE AS $$
    SELECT c.relname::TEXT, i.inhdetachpending
    FROM pg_inherits i
    JOIN pg_class c ON c.oid = i.inhrelid
    WHERE i.inhparent = 'audit_logs'::regclass
      AND c.relname ~ '^audit_logs_[0-9]{4}_[0-9]{2}$'
      AND (to_date(substr(c.relname, 12), 'YYYY_MM') + INTERVAL '1 month')::DATE <= p_cutoff
    ORDER BY c.relname
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION audit_list_expired_partitions(DATE) FROM PUBLIC;

-- Brings the default partition back to what it is for: events of months that
-- have no partition yet, and nothing else.
--
--   * Rows of months in [p_heal_from, p_heal_end) are moved into partitions of
--     their own, made here: a month's partition cannot be made while the
--     default partition holds rows of it.
--   * With p_prune_before set, rows older than it are dropped: retention drops
--     whole monthly partitions, which never reaches the default one.
--
-- No row is updated or deleted, so the append-only trigger is untouched: the
-- default partition is detached whole, a fresh one takes its place, and the
-- rows kept are copied back as they were (ids, times and all) before the old
-- table is dropped. It all happens in the caller's transaction, under an
-- exclusive lock on audit_logs, so it is only ever taken when there is
-- something to do; otherwise it returns at once, locking nothing.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_reconcile_default_partition(
    p_heal_from DATE,
    p_heal_end DATE,
    p_prune_before DATE,
    OUT healed_months TEXT[],
    OUT pruned_count BIGINT
)
LANGUAGE plpgsql AS $$
DECLARE
    v_heal  BOOLEAN := p_heal_from IS NOT NULL AND p_heal_end IS NOT NULL;
    v_from  TIMESTAMPTZ := p_heal_from::TIMESTAMP AT TIME ZONE 'UTC';
    v_to    TIMESTAMPTZ := p_heal_end::TIMESTAMP AT TIME ZONE 'UTC';
    v_prune TIMESTAMPTZ := CASE WHEN p_prune_before IS NOT NULL
                                THEN p_prune_before::TIMESTAMP AT TIME ZONE 'UTC' END;
    v_work  BOOLEAN := FALSE;
    v_month TIMESTAMP;
    v_held  BOOLEAN;
BEGIN
    healed_months := ARRAY[]::TEXT[];
    pruned_count := 0;
    IF to_regclass('audit_logs_default') IS NULL THEN
        RETURN;
    END IF;
    -- Nothing to do (the usual case): no lock taken
    EXECUTE 'SELECT EXISTS (SELECT 1 FROM audit_logs_default
                            WHERE ($1::TIMESTAMPTZ IS NOT NULL AND created_at < $1)
                               OR ($2 AND created_at >= $3 AND created_at < $4))'
        INTO v_work USING v_prune, v_heal, v_from, v_to;
    IF NOT v_work THEN
        RETURN;
    END IF;

    -- Every institution's rows are moved, as the schema owner
    PERFORM set_config('app.bypass_rls', 'on', true);

    ALTER TABLE audit_logs DETACH PARTITION audit_logs_default;
    ALTER TABLE audit_logs_default RENAME TO audit_logs_default_reconcile;
    CREATE TABLE audit_logs_default PARTITION OF audit_logs DEFAULT;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'crm_app') THEN
        REVOKE ALL ON audit_logs_default FROM crm_app;
    END IF;

    -- The default partition is empty now, so the months it held can have
    -- partitions of their own before their rows go back
    IF v_heal THEN
        FOR v_month IN
            SELECT generate_series(date_trunc('month', p_heal_from::TIMESTAMP),
                                   date_trunc('month', p_heal_end::TIMESTAMP) - INTERVAL '1 day',
                                   INTERVAL '1 month')
        LOOP
            EXECUTE 'SELECT EXISTS (SELECT 1 FROM audit_logs_default_reconcile
                                    WHERE created_at >= $1 AND created_at < $2)'
                INTO v_held USING v_month AT TIME ZONE 'UTC', (v_month + INTERVAL '1 month') AT TIME ZONE 'UTC';
            IF v_held AND audit_ensure_month_partition(v_month::DATE) = 'created' THEN
                healed_months := healed_months || ('audit_logs_' || to_char(v_month, 'YYYY_MM'));
            END IF;
        END LOOP;
    END IF;

    EXECUTE 'SELECT COUNT(*) FROM audit_logs_default_reconcile
             WHERE $1::TIMESTAMPTZ IS NOT NULL AND created_at < $1'
        INTO pruned_count USING v_prune;

    -- Back as they were; healed months land in their new partitions, the
    -- rest in the fresh default partition, and expired rows nowhere
    EXECUTE 'INSERT INTO audit_logs (
                 id, institution_id, created_at, category, action, outcome, severity,
                 actor_user_id, actor_role_id, actor_role_slug, actor_identifier,
                 resource_type, resource_id, resource_label, summary, changes, metadata,
                 request_id, ip_address, user_agent
             ) OVERRIDING SYSTEM VALUE
             SELECT
                 id, institution_id, created_at, category, action, outcome, severity,
                 actor_user_id, actor_role_id, actor_role_slug, actor_identifier,
                 resource_type, resource_id, resource_label, summary, changes, metadata,
                 request_id, ip_address, user_agent
             FROM audit_logs_default_reconcile
             WHERE $1::TIMESTAMPTZ IS NULL OR created_at >= $1'
        USING v_prune;

    DROP TABLE audit_logs_default_reconcile;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION audit_reconcile_default_partition(DATE, DATE, DATE) FROM PUBLIC;

-- +goose Down
DROP FUNCTION IF EXISTS audit_reconcile_default_partition(DATE, DATE, DATE);
DROP FUNCTION IF EXISTS audit_list_expired_partitions(DATE);
DROP INDEX IF EXISTS idx_users_email_trgm;
DROP INDEX IF EXISTS idx_audit_logs_inst_critical;
DROP INDEX IF EXISTS idx_audit_logs_search_trgm;
