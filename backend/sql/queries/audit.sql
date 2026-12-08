-- One event, written by audit.LogTx inside the transaction of the change it
-- records, so the two commit or roll back together
-- name: InsertAuditLog :exec
INSERT INTO audit_logs (
    institution_id, category, action, outcome, severity,
    actor_user_id, actor_role_id, actor_role_slug, actor_identifier,
    resource_type, resource_id, resource_label, summary, changes, metadata,
    request_id, ip_address, user_agent
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(category)::TEXT, sqlc.arg(action)::TEXT,
    sqlc.arg(outcome)::TEXT, sqlc.arg(severity)::TEXT,
    sqlc.narg(actor_user_id)::BIGINT, sqlc.narg(actor_role_id)::INT,
    sqlc.arg(actor_role_slug)::TEXT, sqlc.arg(actor_identifier)::TEXT,
    sqlc.arg(resource_type)::TEXT, sqlc.arg(resource_id)::TEXT, sqlc.arg(resource_label)::TEXT,
    sqlc.arg(summary)::TEXT, sqlc.arg(changes)::JSONB, sqlc.arg(metadata)::JSONB,
    sqlc.arg(request_id)::TEXT, sqlc.arg(ip_address)::TEXT, sqlc.arg(user_agent)::TEXT
);

-- A batch of one institution's events in one statement, from the asynchronous
-- writer. Absent actors are sent as 0 (arrays of a fixed type cannot hold
-- NULL here), and changes and metadata as JSON text.
-- name: InsertAuditLogsBatch :exec
INSERT INTO audit_logs (
    institution_id, created_at, category, action, outcome, severity,
    actor_user_id, actor_role_id, actor_role_slug, actor_identifier,
    resource_type, resource_id, resource_label, summary, changes, metadata,
    request_id, ip_address, user_agent
)
SELECT
    sqlc.arg(institution_id)::INT, e.created_at, e.category, e.action, e.outcome, e.severity,
    NULLIF(e.actor_user_id, 0), NULLIF(e.actor_role_id, 0), e.actor_role_slug, e.actor_identifier,
    e.resource_type, e.resource_id, e.resource_label, e.summary, e.changes::JSONB, e.metadata::JSONB,
    e.request_id, e.ip_address, e.user_agent
FROM (
    -- Arrays of equal length, unnested side by side into rows
    SELECT
        unnest(sqlc.arg(created_at)::TIMESTAMPTZ[]) AS created_at,
        unnest(sqlc.arg(category)::TEXT[]) AS category,
        unnest(sqlc.arg(action)::TEXT[]) AS action,
        unnest(sqlc.arg(outcome)::TEXT[]) AS outcome,
        unnest(sqlc.arg(severity)::TEXT[]) AS severity,
        unnest(sqlc.arg(actor_user_id)::BIGINT[]) AS actor_user_id,
        unnest(sqlc.arg(actor_role_id)::INT[]) AS actor_role_id,
        unnest(sqlc.arg(actor_role_slug)::TEXT[]) AS actor_role_slug,
        unnest(sqlc.arg(actor_identifier)::TEXT[]) AS actor_identifier,
        unnest(sqlc.arg(resource_type)::TEXT[]) AS resource_type,
        unnest(sqlc.arg(resource_id)::TEXT[]) AS resource_id,
        unnest(sqlc.arg(resource_label)::TEXT[]) AS resource_label,
        unnest(sqlc.arg(summary)::TEXT[]) AS summary,
        unnest(sqlc.arg(changes)::TEXT[]) AS changes,
        unnest(sqlc.arg(metadata)::TEXT[]) AS metadata,
        unnest(sqlc.arg(request_id)::TEXT[]) AS request_id,
        unnest(sqlc.arg(ip_address)::TEXT[]) AS ip_address,
        unnest(sqlc.arg(user_agent)::TEXT[]) AS user_agent
) AS e;

-- A page of an institution's events, newest first, cut on (created_at, id):
-- the next page starts below the last row of this one, so pages cost the same
-- however deep they go. The window bounds created_at, which keeps the scan to
-- the partitions it spans. Callers ask for one row more than they show, to
-- learn whether there is another page without counting. Searching is
-- SearchAuditLogsCursor, so this plan never carries a search it does not use.
-- name: ListAuditLogsCursor :many
SELECT
    a.id, a.created_at, a.category, a.action, a.outcome, a.severity,
    a.actor_user_id, a.actor_role_id, a.actor_role_slug, a.actor_identifier,
    a.resource_type, a.resource_id, a.resource_label, a.summary, a.changes, a.metadata,
    a.request_id, a.ip_address, a.user_agent,
    COALESCE(u.full_name, '')::TEXT AS actor_name,
    COALESCE(u.email, '')::TEXT AS actor_email
FROM audit_logs a
LEFT JOIN users u ON u.id = a.actor_user_id AND u.institution_id = a.institution_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.created_at >= sqlc.arg(from_at)::TIMESTAMPTZ
  AND a.created_at <= sqlc.arg(to_at)::TIMESTAMPTZ
  AND (
      sqlc.narg(before_created_at)::TIMESTAMPTZ IS NULL
      OR (a.created_at, a.id) < (sqlc.narg(before_created_at)::TIMESTAMPTZ, sqlc.arg(before_id)::BIGINT)
  )
  AND (sqlc.narg(category)::TEXT IS NULL OR a.category = sqlc.narg(category)::TEXT)
  AND (sqlc.narg(action)::TEXT IS NULL OR a.action = sqlc.narg(action)::TEXT)
  AND (sqlc.narg(outcome)::TEXT IS NULL OR a.outcome = sqlc.narg(outcome)::TEXT)
  AND (sqlc.narg(severity)::TEXT IS NULL OR a.severity = sqlc.narg(severity)::TEXT)
  AND (sqlc.narg(actor_user_id)::BIGINT IS NULL OR a.actor_user_id = sqlc.narg(actor_user_id)::BIGINT)
  AND (sqlc.narg(resource_type)::TEXT IS NULL OR a.resource_type = sqlc.narg(resource_type)::TEXT)
  AND (sqlc.narg(resource_id)::TEXT IS NULL OR a.resource_id = sqlc.narg(resource_id)::TEXT)
  AND (sqlc.narg(request_id)::TEXT IS NULL OR a.request_id = sqlc.narg(request_id)::TEXT)
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- ListAuditLogsCursor narrowed to events matching a search, a LIKE pattern
-- (escaped by the caller): in one of the event's text fields, or in its
-- actor's name or email. The concatenation is idx_audit_logs_search_trgm's
-- expression, so the trigram index finds candidates; the per-field test
-- after it drops matches that only span two fields. The actors are gathered
-- first into an array, which (unlike IN (subquery)) the planner can probe the
-- actor index with, alongside the trigram index.
-- name: SearchAuditLogsCursor :many
SELECT
    a.id, a.created_at, a.category, a.action, a.outcome, a.severity,
    a.actor_user_id, a.actor_role_id, a.actor_role_slug, a.actor_identifier,
    a.resource_type, a.resource_id, a.resource_label, a.summary, a.changes, a.metadata,
    a.request_id, a.ip_address, a.user_agent,
    COALESCE(u.full_name, '')::TEXT AS actor_name,
    COALESCE(u.email, '')::TEXT AS actor_email
FROM audit_logs a
LEFT JOIN users u ON u.id = a.actor_user_id AND u.institution_id = a.institution_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.created_at >= sqlc.arg(from_at)::TIMESTAMPTZ
  AND a.created_at <= sqlc.arg(to_at)::TIMESTAMPTZ
  AND (
      sqlc.narg(before_created_at)::TIMESTAMPTZ IS NULL
      OR (a.created_at, a.id) < (sqlc.narg(before_created_at)::TIMESTAMPTZ, sqlc.arg(before_id)::BIGINT)
  )
  AND (sqlc.narg(category)::TEXT IS NULL OR a.category = sqlc.narg(category)::TEXT)
  AND (sqlc.narg(action)::TEXT IS NULL OR a.action = sqlc.narg(action)::TEXT)
  AND (sqlc.narg(outcome)::TEXT IS NULL OR a.outcome = sqlc.narg(outcome)::TEXT)
  AND (sqlc.narg(severity)::TEXT IS NULL OR a.severity = sqlc.narg(severity)::TEXT)
  AND (sqlc.narg(actor_user_id)::BIGINT IS NULL OR a.actor_user_id = sqlc.narg(actor_user_id)::BIGINT)
  AND (sqlc.narg(resource_type)::TEXT IS NULL OR a.resource_type = sqlc.narg(resource_type)::TEXT)
  AND (sqlc.narg(resource_id)::TEXT IS NULL OR a.resource_id = sqlc.narg(resource_id)::TEXT)
  AND (sqlc.narg(request_id)::TEXT IS NULL OR a.request_id = sqlc.narg(request_id)::TEXT)
  AND (
      (
          (a.summary || ' ' || a.action || ' ' || a.resource_label || ' ' || a.actor_identifier || ' ' || a.request_id) ILIKE sqlc.arg(search)::TEXT
          AND (
              a.summary ILIKE sqlc.arg(search)::TEXT
              OR a.action ILIKE sqlc.arg(search)::TEXT
              OR a.resource_label ILIKE sqlc.arg(search)::TEXT
              OR a.actor_identifier ILIKE sqlc.arg(search)::TEXT
              OR a.request_id ILIKE sqlc.arg(search)::TEXT
          )
      )
      OR a.actor_user_id = ANY (ARRAY(
          SELECT u2.id
          FROM users u2
          WHERE u2.institution_id = sqlc.arg(institution_id)::INT
            AND (u2.full_name ILIKE sqlc.arg(search)::TEXT OR u2.email ILIKE sqlc.arg(search)::TEXT)
      ))
  )
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- A search pattern is only selective enough to use the trigram index once its
-- value is known, but after a few runs PostgreSQL may keep one generic plan
-- for a prepared statement, planned without it. A search's transaction asks
-- for a plan per execution instead (only for its own statements: it ends
-- with the transaction).
-- name: UseCustomPlans :exec
SELECT set_config('plan_cache_mode', 'force_custom_plan', true);

-- The security console's headline figures, in one pass over the window
-- (from_at..to_at), with the last day's counted apart
-- name: GetAuditStats :one
SELECT
    COUNT(*)::BIGINT AS total_events,
    (COUNT(*) FILTER (WHERE a.created_at >= sqlc.arg(since)::TIMESTAMPTZ))::BIGINT AS last_24h,
    (COUNT(*) FILTER (WHERE a.created_at >= sqlc.arg(since)::TIMESTAMPTZ
                        AND a.action = 'auth.login.failed'))::BIGINT AS failed_logins_24h,
    (COUNT(*) FILTER (WHERE a.created_at >= sqlc.arg(since)::TIMESTAMPTZ
                        AND a.action = 'rbac.access.denied'))::BIGINT AS denied_requests_24h,
    (COUNT(*) FILTER (WHERE a.category = 'access' AND a.outcome = 'success'))::BIGINT AS access_changes,
    (COUNT(*) FILTER (WHERE a.severity = 'critical'))::BIGINT AS critical_events
FROM audit_logs a
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.created_at >= sqlc.arg(from_at)::TIMESTAMPTZ
  AND a.created_at <= sqlc.arg(to_at)::TIMESTAMPTZ;

-- Whether an institution exists, before a sign-in to it is recorded
-- name: AuditInstitutionExists :one
SELECT EXISTS (SELECT 1 FROM institutions WHERE id = $1)::BOOLEAN;
