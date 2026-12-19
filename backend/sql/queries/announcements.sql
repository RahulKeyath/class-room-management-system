-- ============================================================
-- announcements.sql — sqlc queries for announcements and notifications
-- ============================================================
--
-- Who an announcement reaches is worked out when an account reads, never
-- stored per recipient. The reads that need it (an account's feed in either
-- order, its unread count, and whether it may see one item) share these
-- blocks, copied verbatim between their markers; announcements_test.go fails
-- if the copies drift apart.
--
--   actor_scope: the signed-in account, resolved once: its role, its
--     watermark, its own active student record (the grades and sections it
--     is placed or enrolled in) and its active wards'.
--   selectors: the ids of the announcements addressed to it by a selector,
--     found from the selectors index alone, so a feed never reads other
--     accounts' alerts.
--   candidates: those, and the school-wide announcements live now (within
--     the feed's date window, when it has one).
--   feed: a feed's row, and its filters.
--   eligibility: the exact rule, recipient group included, for one row.

-- An account's feed: pinned first, then newest, cut on (pinned, publish_at,
-- id) so every page costs the same, optionally within a window of publish
-- times. An item is read once the account opened it or marked everything up
-- to it read, unless it marked the item unread since (marked_unread, which
-- overrides the watermark); nothing addressed to an account can be hidden
-- from it.
-- name: ListMyNotificationsCursor :many
WITH
-- shared:actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        u.institution_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in (as a teacher's reach counts them)
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids,
        COALESCE(wm.read_all_before, '1970-01-01T00:00:00Z')::TIMESTAMPTZ AS read_all_before
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards, and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
    ) w
    LEFT JOIN notification_watermarks wm ON wm.institution_id = u.institution_id AND wm.user_id = u.id
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:actor_scope:end
,
-- shared:candidates:begin
candidates AS (
    -- School-wide announcements live now: a range of
    -- idx_announcements_inst_school_feed (cut to the date window, a bound
    -- in custom and generic plans alike), scheduled ones never read
    SELECT a.id
    FROM announcements a
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      AND a.status = 'published' AND a.audience_type = 'school'
      AND a.publish_at <= NOW()
      AND a.publish_at >= COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
      AND a.publish_at <= COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
      AND EXISTS (SELECT 1 FROM actor_scope)
    UNION
    SELECT sel.announcement_id
    FROM (
        -- shared:selectors:begin
        -- One arm per selector type, each an index range of
        -- idx_announcement_targets_lookup: the actor's ids are scalar
        -- subqueries (evaluated once, before the scan), never join columns,
        -- which would turn the lookup into a scan of every selector of the
        -- institution. No array holds a NULL.
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
        -- shared:selectors:end
    ) sel
)
-- shared:candidates:end
-- shared:feed:begin
SELECT
    a.id, a.kind, a.category, a.priority, a.title, a.body,
    a.audience_type, a.recipient_group, a.pinned, a.publish_at, a.expires_at, a.link_path,
    COALESCE(au.full_name, '')::TEXT AS author_name,
    (NOT COALESCE(r.marked_unread, FALSE)
     AND (r.read_at IS NOT NULL OR a.publish_at <= sc.read_all_before))::BOOLEAN AS is_read,
    -- Never set on an unread override (chk_notification_receipts_read_xor_unread)
    r.read_at
FROM candidates cand
JOIN announcements a ON a.id = cand.id
CROSS JOIN actor_scope sc
LEFT JOIN notification_receipts r ON r.announcement_id = a.id AND r.user_id = sc.user_id
LEFT JOIN users au ON au.id = a.author_user_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.status = 'published'
  AND a.publish_at <= NOW()
  AND (a.expires_at IS NULL OR a.expires_at > NOW())
  AND a.publish_at >= COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
  AND a.publish_at <= COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
  AND (NOT sqlc.arg(unread_only)::BOOLEAN
       OR COALESCE(r.marked_unread, FALSE)
       OR (r.read_at IS NULL AND a.publish_at > sc.read_all_before))
  AND (cardinality(sqlc.arg(kinds)::TEXT[]) = 0 OR a.kind = ANY (sqlc.arg(kinds)::TEXT[]))
  AND (sqlc.arg(category)::TEXT = '' OR a.category = sqlc.arg(category)::TEXT)
  AND (sqlc.arg(search)::TEXT = ''
       OR ((a.title || ' ' || a.body) ILIKE sqlc.arg(search)::TEXT
           AND (a.title ILIKE sqlc.arg(search)::TEXT OR a.body ILIKE sqlc.arg(search)::TEXT)))
  -- shared:eligibility:begin
  AND (
      (a.audience_type = 'school' AND (
          a.recipient_group = 'all'
          OR (a.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
          OR (a.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
      ))
      OR (a.audience_type = 'roles' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'role'
            AND t.target_id = sc.role_id AND t.announcement_id = a.id
      ))
      OR (a.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'grade' AND t.announcement_id = a.id
            AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                 OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
      ))
      OR (a.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'section' AND t.announcement_id = a.id
            AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                 OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
      ))
      OR (a.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.announcement_id = a.id
            AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                 OR (t.target_type = 'student'
                     AND ((a.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                          OR (a.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
      ))
  )
  -- shared:eligibility:end
-- shared:feed:end
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (a.pinned, a.publish_at, a.id) < (sqlc.arg(before_pinned)::BOOLEAN, sqlc.arg(before_publish_at)::TIMESTAMPTZ, sqlc.arg(before_id)::BIGINT))
ORDER BY a.pinned DESC, a.publish_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- The same feed newest first, pinned or not, cut on (publish_at, id): the
-- bell's latest, which old pinned notices must never crowd out.
-- name: ListMyRecentNotificationsCursor :many
WITH
-- shared:actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        u.institution_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in (as a teacher's reach counts them)
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids,
        COALESCE(wm.read_all_before, '1970-01-01T00:00:00Z')::TIMESTAMPTZ AS read_all_before
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards, and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
    ) w
    LEFT JOIN notification_watermarks wm ON wm.institution_id = u.institution_id AND wm.user_id = u.id
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:actor_scope:end
,
-- shared:candidates:begin
candidates AS (
    -- School-wide announcements live now: a range of
    -- idx_announcements_inst_school_feed (cut to the date window, a bound
    -- in custom and generic plans alike), scheduled ones never read
    SELECT a.id
    FROM announcements a
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      AND a.status = 'published' AND a.audience_type = 'school'
      AND a.publish_at <= NOW()
      AND a.publish_at >= COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
      AND a.publish_at <= COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
      AND EXISTS (SELECT 1 FROM actor_scope)
    UNION
    SELECT sel.announcement_id
    FROM (
        -- shared:selectors:begin
        -- One arm per selector type, each an index range of
        -- idx_announcement_targets_lookup: the actor's ids are scalar
        -- subqueries (evaluated once, before the scan), never join columns,
        -- which would turn the lookup into a scan of every selector of the
        -- institution. No array holds a NULL.
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
        -- shared:selectors:end
    ) sel
)
-- shared:candidates:end
-- shared:feed:begin
SELECT
    a.id, a.kind, a.category, a.priority, a.title, a.body,
    a.audience_type, a.recipient_group, a.pinned, a.publish_at, a.expires_at, a.link_path,
    COALESCE(au.full_name, '')::TEXT AS author_name,
    (NOT COALESCE(r.marked_unread, FALSE)
     AND (r.read_at IS NOT NULL OR a.publish_at <= sc.read_all_before))::BOOLEAN AS is_read,
    -- Never set on an unread override (chk_notification_receipts_read_xor_unread)
    r.read_at
FROM candidates cand
JOIN announcements a ON a.id = cand.id
CROSS JOIN actor_scope sc
LEFT JOIN notification_receipts r ON r.announcement_id = a.id AND r.user_id = sc.user_id
LEFT JOIN users au ON au.id = a.author_user_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.status = 'published'
  AND a.publish_at <= NOW()
  AND (a.expires_at IS NULL OR a.expires_at > NOW())
  AND a.publish_at >= COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
  AND a.publish_at <= COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
  AND (NOT sqlc.arg(unread_only)::BOOLEAN
       OR COALESCE(r.marked_unread, FALSE)
       OR (r.read_at IS NULL AND a.publish_at > sc.read_all_before))
  AND (cardinality(sqlc.arg(kinds)::TEXT[]) = 0 OR a.kind = ANY (sqlc.arg(kinds)::TEXT[]))
  AND (sqlc.arg(category)::TEXT = '' OR a.category = sqlc.arg(category)::TEXT)
  AND (sqlc.arg(search)::TEXT = ''
       OR ((a.title || ' ' || a.body) ILIKE sqlc.arg(search)::TEXT
           AND (a.title ILIKE sqlc.arg(search)::TEXT OR a.body ILIKE sqlc.arg(search)::TEXT)))
  -- shared:eligibility:begin
  AND (
      (a.audience_type = 'school' AND (
          a.recipient_group = 'all'
          OR (a.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
          OR (a.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
      ))
      OR (a.audience_type = 'roles' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'role'
            AND t.target_id = sc.role_id AND t.announcement_id = a.id
      ))
      OR (a.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'grade' AND t.announcement_id = a.id
            AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                 OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
      ))
      OR (a.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.target_type = 'section' AND t.announcement_id = a.id
            AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                 OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
      ))
      OR (a.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM announcement_targets t
          WHERE t.institution_id = a.institution_id AND t.announcement_id = a.id
            AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                 OR (t.target_type = 'student'
                     AND ((a.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                          OR (a.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
      ))
  )
  -- shared:eligibility:end
-- shared:feed:end
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (a.publish_at, a.id) < (sqlc.arg(before_publish_at)::TIMESTAMPTZ, sqlc.arg(before_id)::BIGINT))
ORDER BY a.publish_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- How many of an account's live items it has not read, counted up to 100
-- (the bell shows "99+" beyond), and when the newest of them was published.
-- Only what was published after the account's watermark can be unread,
-- besides what it marked unread itself, so the candidates are those two: the
-- selectors' arms cut at the watermark, and its unread overrides (a partial
-- index of its own rows). An account that keeps up reads a handful of rows
-- however long the institution's history.
-- name: CountUnreadNotifications :one
WITH
-- shared:actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        u.institution_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in (as a teacher's reach counts them)
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids,
        COALESCE(wm.read_all_before, '1970-01-01T00:00:00Z')::TIMESTAMPTZ AS read_all_before
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards, and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
    ) w
    LEFT JOIN notification_watermarks wm ON wm.institution_id = u.institution_id AND wm.user_id = u.id
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:actor_scope:end
,
unread_candidates AS (
    SELECT a.id, a.institution_id, a.audience_type, a.recipient_group, a.publish_at
    FROM announcements a
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      AND a.status = 'published' AND a.audience_type = 'school'
      AND a.publish_at > (SELECT sc.read_all_before FROM actor_scope sc)
      AND a.publish_at <= NOW()
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
    UNION
    SELECT a.id, a.institution_id, a.audience_type, a.recipient_group, a.publish_at
    FROM (
        -- shared:selectors:begin
        -- One arm per selector type, each an index range of
        -- idx_announcement_targets_lookup: the actor's ids are scalar
        -- subqueries (evaluated once, before the scan), never join columns,
        -- which would turn the lookup into a scan of every selector of the
        -- institution. No array holds a NULL.
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'role'
          AND t.target_id = (SELECT sc.role_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'user'
          AND t.target_id = (SELECT sc.user_id FROM actor_scope sc)
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
          AND t.target_id = ANY ((SELECT sc.student_grade_ids || sc.ward_grade_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
          AND t.target_id = ANY ((SELECT sc.student_section_ids || sc.ward_section_ids FROM actor_scope sc)::BIGINT[])
        UNION ALL
        SELECT t.announcement_id FROM announcement_targets t
        WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
          AND t.target_id = ANY ((SELECT array_remove(array_append(sc.ward_ids, sc.student_id), NULL) FROM actor_scope sc)::BIGINT[])
        -- shared:selectors:end
    ) sel
    JOIN announcements a ON a.id = sel.announcement_id
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      AND a.status = 'published'
      AND a.publish_at > (SELECT sc.read_all_before FROM actor_scope sc)
      AND a.publish_at <= NOW()
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
    UNION
    -- Marked unread, however old (idx_notification_receipts_inst_user_unread);
    -- still only counted below if still addressed to the account
    SELECT a.id, a.institution_id, a.audience_type, a.recipient_group, a.publish_at
    FROM notification_receipts r
    JOIN announcements a ON a.id = r.announcement_id AND a.institution_id = r.institution_id
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      AND r.user_id = sqlc.arg(user_id)::BIGINT
      AND r.marked_unread
      AND a.status = 'published'
      AND a.publish_at <= NOW()
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
)
SELECT
    COUNT(*)::BIGINT AS unread,
    MAX(unread_items.publish_at)::TIMESTAMPTZ AS latest_unread_at
FROM (
    SELECT a.publish_at
    FROM unread_candidates a
    CROSS JOIN actor_scope sc
    -- Not opened (an unread override has no read_at)
    WHERE NOT EXISTS (
        SELECT 1 FROM notification_receipts r
        WHERE r.announcement_id = a.id AND r.user_id = sc.user_id
          AND r.read_at IS NOT NULL
    )
    -- shared:eligibility:begin
    AND (
        (a.audience_type = 'school' AND (
            a.recipient_group = 'all'
            OR (a.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
            OR (a.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
        ))
        OR (a.audience_type = 'roles' AND EXISTS (
            SELECT 1 FROM announcement_targets t
            WHERE t.institution_id = a.institution_id AND t.target_type = 'role'
              AND t.target_id = sc.role_id AND t.announcement_id = a.id
        ))
        OR (a.audience_type = 'grades' AND EXISTS (
            SELECT 1 FROM announcement_targets t
            WHERE t.institution_id = a.institution_id AND t.target_type = 'grade' AND t.announcement_id = a.id
              AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                   OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
        ))
        OR (a.audience_type = 'sections' AND EXISTS (
            SELECT 1 FROM announcement_targets t
            WHERE t.institution_id = a.institution_id AND t.target_type = 'section' AND t.announcement_id = a.id
              AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                   OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
        ))
        OR (a.audience_type = 'individuals' AND EXISTS (
            SELECT 1 FROM announcement_targets t
            WHERE t.institution_id = a.institution_id AND t.announcement_id = a.id
              AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                   OR (t.target_type = 'student'
                       AND ((a.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                            OR (a.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
        ))
    )
    -- shared:eligibility:end
    -- The newest 100, so the newest is always among them
    ORDER BY a.publish_at DESC, a.id DESC
    LIMIT 100
) unread_items;

-- Whether an account may see one announcement now: published, live and
-- addressed to it. Receipts are only written for items that pass, so no
-- account can learn of (or mark) another's by guessing ids.
-- name: CheckNotificationVisible :one
WITH
-- shared:actor_scope:begin
actor_scope AS MATERIALIZED (
    SELECT
        u.id AS user_id,
        u.institution_id,
        COALESCE(u.role_id, 0)::BIGINT AS role_id,
        st.id AS student_id,
        (st.id IS NOT NULL) AS is_active_student,
        -- Its own grades and sections: where it is placed, and every active
        -- class it is enrolled in (as a teacher's reach counts them)
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.grade_ids, st.grade_id), NULL) END)::BIGINT[] AS student_grade_ids,
        (CASE WHEN st.id IS NULL THEN '{}'
              ELSE array_remove(array_append(se.section_ids, st.section_id), NULL) END)::BIGINT[] AS student_section_ids,
        w.ward_ids,
        w.ward_grade_ids,
        w.ward_section_ids,
        COALESCE(wm.read_all_before, '1970-01-01T00:00:00Z')::TIMESTAMPTZ AS read_all_before
    FROM users u
    LEFT JOIN LATERAL (
        SELECT s.id, COALESCE(s.grade_id, c.grade_id)::BIGINT AS grade_id, s.section_id
        FROM students s
        LEFT JOIN classes c ON c.id = s.section_id
        WHERE s.user_id = u.id AND s.institution_id = u.institution_id AND s.enrollment_status = 'active'
        LIMIT 1
    ) st ON TRUE
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE ce.student_id = u.id
    ) se
    -- Its active wards, and theirs the same way
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(DISTINCT ws.id), '{}')::BIGINT[] AS ward_ids,
            COALESCE(
                array_agg(DISTINCT COALESCE(ws.grade_id, wc.grade_id)::BIGINT)
                    FILTER (WHERE COALESCE(ws.grade_id, wc.grade_id) IS NOT NULL)
                || array_agg(DISTINCT ec.grade_id::BIGINT) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_grade_ids,
            COALESCE(
                array_agg(DISTINCT ws.section_id) FILTER (WHERE ws.section_id IS NOT NULL)
                || array_agg(DISTINCT ec.id) FILTER (WHERE ec.id IS NOT NULL),
                '{}')::BIGINT[] AS ward_section_ids
        FROM guardians g
        JOIN student_guardians sg ON sg.guardian_id = g.id
        JOIN students ws ON ws.id = sg.student_id AND ws.institution_id = u.institution_id AND ws.enrollment_status = 'active'
        LEFT JOIN classes wc ON wc.id = ws.section_id
        LEFT JOIN class_enrolments ce ON ce.student_id = ws.user_id
        LEFT JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = u.institution_id AND ec.status = 'active'
        WHERE g.user_id = u.id AND g.institution_id = u.institution_id
    ) w
    LEFT JOIN notification_watermarks wm ON wm.institution_id = u.institution_id AND wm.user_id = u.id
    WHERE u.id = sqlc.arg(user_id)::BIGINT
      AND u.institution_id = sqlc.arg(institution_id)::INT
      AND u.status = 'active'
)
-- shared:actor_scope:end
SELECT EXISTS (
    SELECT 1
    FROM announcements a
    CROSS JOIN actor_scope sc
    WHERE a.id = sqlc.arg(announcement_id)::BIGINT
      AND a.institution_id = sqlc.arg(institution_id)::INT
      AND a.status = 'published'
      AND a.publish_at <= NOW()
      AND (a.expires_at IS NULL OR a.expires_at > NOW())
      -- shared:eligibility:begin
      AND (
          (a.audience_type = 'school' AND (
              a.recipient_group = 'all'
              OR (a.recipient_group IN ('students_and_parents', 'students') AND sc.is_active_student)
              OR (a.recipient_group IN ('students_and_parents', 'parents') AND cardinality(sc.ward_ids) > 0)
          ))
          OR (a.audience_type = 'roles' AND EXISTS (
              SELECT 1 FROM announcement_targets t
              WHERE t.institution_id = a.institution_id AND t.target_type = 'role'
                AND t.target_id = sc.role_id AND t.announcement_id = a.id
          ))
          OR (a.audience_type = 'grades' AND EXISTS (
              SELECT 1 FROM announcement_targets t
              WHERE t.institution_id = a.institution_id AND t.target_type = 'grade' AND t.announcement_id = a.id
                AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_grade_ids))
                     OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_grade_ids)))
          ))
          OR (a.audience_type = 'sections' AND EXISTS (
              SELECT 1 FROM announcement_targets t
              WHERE t.institution_id = a.institution_id AND t.target_type = 'section' AND t.announcement_id = a.id
                AND ((a.recipient_group IN ('students_and_parents', 'students') AND t.target_id = ANY (sc.student_section_ids))
                     OR (a.recipient_group IN ('students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_section_ids)))
          ))
          OR (a.audience_type = 'individuals' AND EXISTS (
              SELECT 1 FROM announcement_targets t
              WHERE t.institution_id = a.institution_id AND t.announcement_id = a.id
                AND ((t.target_type = 'user' AND t.target_id = sc.user_id)
                     OR (t.target_type = 'student'
                         AND ((a.recipient_group IN ('all', 'students_and_parents', 'students') AND t.target_id = sc.student_id)
                              OR (a.recipient_group IN ('all', 'students_and_parents', 'parents') AND t.target_id = ANY (sc.ward_ids)))))
          ))
      )
      -- shared:eligibility:end
)::BOOLEAN AS visible;

-- Opening an item reads it, ending any unread override; the first opening's
-- time is kept
-- name: UpsertNotificationRead :exec
INSERT INTO notification_receipts (announcement_id, user_id, institution_id, read_at, marked_unread)
VALUES (sqlc.arg(announcement_id)::BIGINT, sqlc.arg(user_id)::BIGINT, sqlc.arg(institution_id)::INT, NOW(), FALSE)
ON CONFLICT (announcement_id, user_id) DO UPDATE
SET read_at = COALESCE(notification_receipts.read_at, EXCLUDED.read_at),
    marked_unread = FALSE;

-- Marking an item unread overrides both its opening and the watermark
-- name: UpsertNotificationUnread :exec
INSERT INTO notification_receipts (announcement_id, user_id, institution_id, read_at, marked_unread)
VALUES (sqlc.arg(announcement_id)::BIGINT, sqlc.arg(user_id)::BIGINT, sqlc.arg(institution_id)::INT, NULL, TRUE)
ON CONFLICT (announcement_id, user_id) DO UPDATE
SET read_at = NULL,
    marked_unread = TRUE;

-- "Mark all as read" ends the unread overrides up to its cutoff too, however
-- far behind the watermark they are. Deleted, not stamped read, so the
-- opened-by count still counts openings only.
-- name: ClearMarkedUnreadUpTo :exec
DELETE FROM notification_receipts r
USING announcements a
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.user_id = sqlc.arg(user_id)::BIGINT
  AND r.marked_unread
  AND a.id = r.announcement_id
  AND a.institution_id = r.institution_id
  AND a.publish_at <= sqlc.arg(up_to)::TIMESTAMPTZ;

-- "Mark all as read": one row per account, only ever moved forward
-- name: UpsertReadWatermark :one
INSERT INTO notification_watermarks (institution_id, user_id, read_all_before, updated_at)
VALUES (sqlc.arg(institution_id)::INT, sqlc.arg(user_id)::BIGINT, sqlc.arg(read_all_before)::TIMESTAMPTZ, NOW())
ON CONFLICT (institution_id, user_id) DO UPDATE
SET read_all_before = GREATEST(notification_watermarks.read_all_before, EXCLUDED.read_all_before),
    updated_at = NOW()
RETURNING read_all_before;

-- ── Broadcasts ──────────────────────────────────────────────────

-- name: CreateAnnouncement :one
INSERT INTO announcements (
    institution_id, author_user_id, kind, category, priority, title, body,
    audience_type, recipient_group, pinned, status, publish_at, expires_at
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(author_user_id)::BIGINT, 'announcement',
    sqlc.arg(category)::TEXT, sqlc.arg(priority)::TEXT, sqlc.arg(title)::TEXT, sqlc.arg(body)::TEXT,
    sqlc.arg(audience_type)::TEXT, sqlc.arg(recipient_group)::TEXT, sqlc.arg(pinned)::BOOLEAN,
    sqlc.arg(status)::TEXT, sqlc.arg(publish_at)::TIMESTAMPTZ, sqlc.narg(expires_at)::TIMESTAMPTZ
)
RETURNING *;

-- Selectors for any number of announcements at once: arrays of equal
-- length, unnested side by side
-- name: InsertAnnouncementTargetsBatch :exec
INSERT INTO announcement_targets (announcement_id, institution_id, target_type, target_id)
SELECT t.announcement_id, sqlc.arg(institution_id)::INT, t.target_type, t.target_id
FROM (
    SELECT
        unnest(sqlc.arg(announcement_ids)::BIGINT[]) AS announcement_id,
        unnest(sqlc.arg(target_types)::TEXT[]) AS target_type,
        unnest(sqlc.arg(target_ids)::BIGINT[]) AS target_id
) AS t
ON CONFLICT (announcement_id, target_type, target_id) DO NOTHING;

-- name: DeleteAnnouncementTargets :exec
DELETE FROM announcement_targets
WHERE announcement_id = sqlc.arg(announcement_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: ListAnnouncementTargets :many
SELECT target_type, target_id
FROM announcement_targets
WHERE announcement_id = sqlc.arg(announcement_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
ORDER BY target_type, target_id;

-- name: GetAnnouncementByID :one
SELECT a.*, COALESCE(u.full_name, '')::TEXT AS author_name
FROM announcements a
LEFT JOIN users u ON u.id = a.author_user_id
WHERE a.id = sqlc.arg(id)::BIGINT AND a.institution_id = sqlc.arg(institution_id)::INT;

-- A broadcast about to be changed, locked until the change commits
-- name: GetAnnouncementForUpdate :one
SELECT *
FROM announcements
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT AND kind = 'announcement'
FOR UPDATE;

-- name: UpdateAnnouncement :one
UPDATE announcements
SET category = sqlc.arg(category)::TEXT,
    priority = sqlc.arg(priority)::TEXT,
    title = sqlc.arg(title)::TEXT,
    body = sqlc.arg(body)::TEXT,
    audience_type = sqlc.arg(audience_type)::TEXT,
    recipient_group = sqlc.arg(recipient_group)::TEXT,
    pinned = sqlc.arg(pinned)::BOOLEAN,
    status = sqlc.arg(status)::TEXT,
    publish_at = sqlc.arg(publish_at)::TIMESTAMPTZ,
    expires_at = sqlc.narg(expires_at)::TIMESTAMPTZ,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND kind = 'announcement' AND status <> 'archived'
RETURNING *;

-- name: ArchiveAnnouncement :one
UPDATE announcements
SET status = 'archived', archived_at = NOW(), pinned = FALSE, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
  AND kind = 'announcement' AND status <> 'archived'
RETURNING *;

-- The broadcast studio: an institution's announcements (never its automated
-- alerts), newest first, cut on (created_at, id), optionally within a window
-- of publish times (idx_announcements_inst_studio_pub). An author filter
-- holds a sender to their own. Effective status (as stateOf): scheduled is published
-- with a publish_at still to come, expired published and past its expiry,
-- and published live now.
-- name: ListAnnouncementsCursor :many
SELECT a.*, COALESCE(u.full_name, '')::TEXT AS author_name
FROM announcements a
LEFT JOIN users u ON u.id = a.author_user_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.kind = 'announcement'
  AND (sqlc.narg(author_user_id)::BIGINT IS NULL OR a.author_user_id = sqlc.narg(author_user_id)::BIGINT)
  AND (sqlc.arg(effective_status)::TEXT = ''
       OR (sqlc.arg(effective_status)::TEXT = 'draft' AND a.status = 'draft')
       OR (sqlc.arg(effective_status)::TEXT = 'scheduled' AND a.status = 'published' AND a.publish_at > NOW())
       OR (sqlc.arg(effective_status)::TEXT = 'published' AND a.status = 'published' AND a.publish_at <= NOW()
           AND (a.expires_at IS NULL OR a.expires_at > NOW()))
       OR (sqlc.arg(effective_status)::TEXT = 'expired' AND a.status = 'published' AND a.publish_at <= NOW()
           AND a.expires_at IS NOT NULL AND a.expires_at <= NOW())
       OR (sqlc.arg(effective_status)::TEXT = 'archived' AND a.status = 'archived'))
  AND (sqlc.arg(category)::TEXT = '' OR a.category = sqlc.arg(category)::TEXT)
  AND (sqlc.arg(audience_type)::TEXT = '' OR a.audience_type = sqlc.arg(audience_type)::TEXT)
  AND a.publish_at >= COALESCE(sqlc.narg(from_at)::TIMESTAMPTZ, '-infinity')
  AND a.publish_at <= COALESCE(sqlc.narg(to_at)::TIMESTAMPTZ, 'infinity')
  AND (sqlc.arg(search)::TEXT = ''
       OR ((a.title || ' ' || a.body) ILIKE sqlc.arg(search)::TEXT
           AND (a.title ILIKE sqlc.arg(search)::TEXT OR a.body ILIKE sqlc.arg(search)::TEXT)))
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (a.created_at, a.id) < (sqlc.arg(before_created_at)::TIMESTAMPTZ, sqlc.arg(before_id)::BIGINT))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- The selectors of a page of announcements with what they name, in one
-- query. A selector whose record is gone reads as an empty label.
-- name: ListAnnouncementTargetLabels :many
SELECT
    t.announcement_id, t.target_type, t.target_id,
    COALESCE(CASE t.target_type
        WHEN 'grade' THEN g.name
        WHEN 'section' THEN cl.name
        WHEN 'role' THEN r.name
        WHEN 'student' THEN su.full_name
        WHEN 'user' THEN uu.full_name
    END, '')::TEXT AS label
FROM announcement_targets t
LEFT JOIN grades g ON t.target_type = 'grade' AND g.id = t.target_id AND g.institution_id = t.institution_id
LEFT JOIN classes cl ON t.target_type = 'section' AND cl.id = t.target_id AND cl.institution_id = t.institution_id
LEFT JOIN roles r ON t.target_type = 'role' AND r.id = t.target_id AND r.institution_id = t.institution_id
LEFT JOIN students s ON t.target_type = 'student' AND s.id = t.target_id AND s.institution_id = t.institution_id
LEFT JOIN users su ON su.id = s.user_id
LEFT JOIN users uu ON t.target_type = 'user' AND uu.id = t.target_id AND uu.institution_id = t.institution_id
WHERE t.institution_id = sqlc.arg(institution_id)::INT
  AND t.announcement_id = ANY (sqlc.arg(announcement_ids)::BIGINT[])
ORDER BY t.announcement_id, t.target_type, label, t.target_id;

-- How many recipients opened one announcement. Items marked read in bulk
-- ("mark all as read") leave no receipt, so are not counted.
-- name: GetAnnouncementReceiptStats :one
SELECT COUNT(*) FILTER (WHERE read_at IS NOT NULL)::BIGINT AS read_count
FROM notification_receipts
WHERE announcement_id = sqlc.arg(announcement_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- ── Selectors: what exists, and what a sender may address ─────

-- Which of the ids are the institution's grades (grades are never inactive)
-- name: ValidateInstitutionGrades :many
SELECT g.id::BIGINT AS id, TRUE::BOOLEAN AS active
FROM grades g
WHERE g.institution_id = sqlc.arg(institution_id)::INT AND g.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- name: ValidateInstitutionSections :many
SELECT c.id, (c.status = 'active')::BOOLEAN AS active
FROM classes c
WHERE c.institution_id = sqlc.arg(institution_id)::INT AND c.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- name: ValidateInstitutionRoles :many
SELECT r.id::BIGINT AS id, (r.status = 'active')::BOOLEAN AS active
FROM roles r
WHERE r.institution_id = sqlc.arg(institution_id)::INT AND r.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- name: ValidateInstitutionStudents :many
SELECT s.id, (s.enrollment_status = 'active')::BOOLEAN AS active
FROM students s
WHERE s.institution_id = sqlc.arg(institution_id)::INT AND s.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- name: ValidateInstitutionUsers :many
SELECT u.id, (u.status = 'active')::BOOLEAN AS active
FROM users u
WHERE u.institution_id = sqlc.arg(institution_id)::INT AND u.id = ANY (sqlc.arg(ids)::BIGINT[]);

-- Which of the sections a teacher teaches now: active, and theirs as class
-- teacher, by an active course assignment or on the timetable
-- name: FilterTeacherSectionIDs :many
SELECT c.id
FROM classes c
WHERE c.institution_id = sqlc.arg(institution_id)::INT
  AND c.id = ANY (sqlc.arg(section_ids)::BIGINT[])
  AND c.status = 'active'
  AND (
      c.teacher_id = sqlc.arg(teacher_user_id)::BIGINT
      OR EXISTS (SELECT 1 FROM course_assignments ca
                 WHERE ca.section_id = c.id AND ca.teacher_id = sqlc.arg(teacher_user_id)::BIGINT AND ca.status = 'active')
      OR EXISTS (SELECT 1 FROM timetable_slots ts
                 WHERE ts.section_id = c.id AND ts.teacher_id = sqlc.arg(teacher_user_id)::BIGINT)
  );

-- Which of the students a teacher teaches: active, and placed (or enrolled)
-- in an active section the teacher teaches
-- name: FilterTeacherStudentIDs :many
SELECT s.id
FROM students s
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.id = ANY (sqlc.arg(student_ids)::BIGINT[])
  AND s.enrollment_status = 'active'
  AND EXISTS (
      SELECT 1 FROM classes c
      WHERE c.institution_id = s.institution_id
        AND c.status = 'active'
        AND (c.id = s.section_id
             OR EXISTS (SELECT 1 FROM class_enrolments ce WHERE ce.class_id = c.id AND ce.student_id = s.user_id))
        AND (
            c.teacher_id = sqlc.arg(teacher_user_id)::BIGINT
            OR EXISTS (SELECT 1 FROM course_assignments ca
                       WHERE ca.section_id = c.id AND ca.teacher_id = sqlc.arg(teacher_user_id)::BIGINT AND ca.status = 'active')
            OR EXISTS (SELECT 1 FROM timetable_slots ts
                       WHERE ts.section_id = c.id AND ts.teacher_id = sqlc.arg(teacher_user_id)::BIGINT)
        )
  );

-- name: ListTargetGrades :many
SELECT g.id::BIGINT AS id, g.name, g.code
FROM grades g
WHERE g.institution_id = sqlc.arg(institution_id)::INT
ORDER BY g.level_order, g.name;

-- Active sections of the current, active or upcoming terms (never an
-- archived year's, which would crowd out the cap), the current term's first;
-- with a teacher, only those they teach (as FilterTeacherSectionIDs)
-- name: ListTargetSections :many
SELECT c.id, c.name, c.section_name, g.name AS grade_name, t.name AS term_name
FROM classes c
JOIN grades g ON g.id = c.grade_id
JOIN academic_terms t ON t.id = c.academic_term_id
WHERE c.institution_id = sqlc.arg(institution_id)::INT
  AND c.status = 'active'
  AND (t.is_current OR t.status IN ('active', 'upcoming'))
  AND (sqlc.narg(teacher_user_id)::BIGINT IS NULL
       OR c.teacher_id = sqlc.narg(teacher_user_id)::BIGINT
       OR EXISTS (SELECT 1 FROM course_assignments ca
                  WHERE ca.section_id = c.id AND ca.teacher_id = sqlc.narg(teacher_user_id)::BIGINT AND ca.status = 'active')
       OR EXISTS (SELECT 1 FROM timetable_slots ts
                  WHERE ts.section_id = c.id AND ts.teacher_id = sqlc.narg(teacher_user_id)::BIGINT))
ORDER BY t.is_current DESC, t.start_date DESC, g.level_order, c.section_name
LIMIT 500;

-- name: ListTargetRoles :many
SELECT r.id::BIGINT AS id, r.name, r.slug
FROM roles r
WHERE r.institution_id = sqlc.arg(institution_id)::INT AND r.status = 'active'
ORDER BY r.name;

-- Active students matching a name or admission number; with a teacher, only
-- those they teach (as FilterTeacherStudentIDs)
-- name: SearchTargetStudents :many
SELECT s.id, u.full_name, s.admission_number, COALESCE(c.name, '')::TEXT AS class_name
FROM students s
JOIN users u ON u.id = s.user_id
LEFT JOIN classes c ON c.id = s.section_id
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.enrollment_status = 'active'
  AND (u.full_name ILIKE sqlc.arg(search)::TEXT OR s.admission_number ILIKE sqlc.arg(search)::TEXT)
  AND (sqlc.narg(teacher_user_id)::BIGINT IS NULL OR EXISTS (
      SELECT 1 FROM classes tc
      WHERE tc.institution_id = s.institution_id
        AND tc.status = 'active'
        AND (tc.id = s.section_id
             OR EXISTS (SELECT 1 FROM class_enrolments ce WHERE ce.class_id = tc.id AND ce.student_id = s.user_id))
        AND (
            tc.teacher_id = sqlc.narg(teacher_user_id)::BIGINT
            OR EXISTS (SELECT 1 FROM course_assignments ca
                       WHERE ca.section_id = tc.id AND ca.teacher_id = sqlc.narg(teacher_user_id)::BIGINT AND ca.status = 'active')
            OR EXISTS (SELECT 1 FROM timetable_slots ts
                       WHERE ts.section_id = tc.id AND ts.teacher_id = sqlc.narg(teacher_user_id)::BIGINT)
        )
  ))
ORDER BY u.full_name, s.id
LIMIT sqlc.arg(page_limit)::INT;

-- Active accounts matching a name or email
-- name: SearchTargetUsers :many
SELECT u.id, u.full_name, u.email, COALESCE(r.name, '')::TEXT AS role_name
FROM users u
LEFT JOIN roles r ON r.id = u.role_id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.status = 'active'
  AND (u.full_name ILIKE sqlc.arg(search)::TEXT OR u.email ILIKE sqlc.arg(search)::TEXT)
ORDER BY u.full_name, u.id
LIMIT sqlc.arg(page_limit)::INT;

-- ── Automated alerts ────────────────────────────────────────────

-- Publishes an automated alert, once per dedupe key: a new key inserts, an
-- archived one comes back as new (published now, to the millisecond like
-- every publish_at, so it survives a browser's Date), and a live one takes the
-- new wording but keeps its place in feeds. prior_status is what the row was
-- before ('' when new), so a revived alert's old receipts can be cleared.
-- name: UpsertDedupedAnnouncement :one
WITH prior AS (
    SELECT p.status
    FROM announcements p
    WHERE p.institution_id = sqlc.arg(institution_id)::INT AND p.dedupe_key = sqlc.arg(dedupe_key)::TEXT
)
INSERT INTO announcements (
    institution_id, author_user_id, kind, category, priority, title, body,
    audience_type, recipient_group, status, publish_at, link_path, dedupe_key
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.narg(author_user_id)::BIGINT, sqlc.arg(kind)::TEXT,
    sqlc.arg(category)::TEXT, sqlc.arg(priority)::TEXT, sqlc.arg(title)::TEXT, sqlc.arg(body)::TEXT,
    sqlc.arg(audience_type)::TEXT, sqlc.arg(recipient_group)::TEXT, 'published', date_trunc('milliseconds', NOW()),
    sqlc.arg(link_path)::TEXT, sqlc.arg(dedupe_key)::TEXT
)
ON CONFLICT (institution_id, dedupe_key) WHERE dedupe_key <> '' DO UPDATE
SET kind = EXCLUDED.kind,
    category = EXCLUDED.category,
    priority = EXCLUDED.priority,
    title = EXCLUDED.title,
    body = EXCLUDED.body,
    audience_type = EXCLUDED.audience_type,
    recipient_group = EXCLUDED.recipient_group,
    link_path = EXCLUDED.link_path,
    author_user_id = EXCLUDED.author_user_id,
    publish_at = CASE WHEN announcements.status = 'archived' THEN EXCLUDED.publish_at ELSE announcements.publish_at END,
    status = 'published',
    archived_at = NULL,
    expires_at = NULL,
    pinned = FALSE,
    updated_at = NOW()
RETURNING id, COALESCE((SELECT prior.status FROM prior), '')::TEXT AS prior_status;

-- UpsertDedupedAnnouncement for an alert that must exist already: it takes
-- the new wording (an archived one comes back as new, as the upsert brings
-- it back), but a key never raised inserts nothing and returns no row, so a
-- change its recipients were never told of stays silent.
-- name: SyncExistingDedupedAnnouncement :one
WITH prior AS (
    SELECT p.status
    FROM announcements p
    WHERE p.institution_id = sqlc.arg(institution_id)::INT
      AND p.dedupe_key = sqlc.arg(dedupe_key)::TEXT
      AND p.dedupe_key <> ''
)
UPDATE announcements a
SET author_user_id = sqlc.narg(author_user_id)::BIGINT,
    kind = sqlc.arg(kind)::TEXT,
    category = sqlc.arg(category)::TEXT,
    priority = sqlc.arg(priority)::TEXT,
    title = sqlc.arg(title)::TEXT,
    body = sqlc.arg(body)::TEXT,
    audience_type = sqlc.arg(audience_type)::TEXT,
    recipient_group = sqlc.arg(recipient_group)::TEXT,
    link_path = sqlc.arg(link_path)::TEXT,
    publish_at = CASE WHEN a.status = 'archived' THEN date_trunc('milliseconds', NOW()) ELSE a.publish_at END,
    status = 'published',
    archived_at = NULL,
    expires_at = NULL,
    pinned = FALSE,
    updated_at = NOW()
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.dedupe_key = sqlc.arg(dedupe_key)::TEXT
  AND a.dedupe_key <> ''
RETURNING a.id, COALESCE((SELECT prior.status FROM prior), '')::TEXT AS prior_status;

-- UpsertDedupedAnnouncement for many alerts of one kind addressed to one
-- student each (a register's absences): arrays of equal length, keys unique
-- name: UpsertDedupedStudentAlerts :many
WITH prior AS (
    SELECT p.dedupe_key, p.status
    FROM announcements p
    WHERE p.institution_id = sqlc.arg(institution_id)::INT AND p.dedupe_key = ANY (sqlc.arg(dedupe_keys)::TEXT[])
)
INSERT INTO announcements (
    institution_id, author_user_id, kind, category, priority, title, body,
    audience_type, recipient_group, status, publish_at, link_path, dedupe_key
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.narg(author_user_id)::BIGINT, sqlc.arg(kind)::TEXT,
    sqlc.arg(category)::TEXT, sqlc.arg(priority)::TEXT, e.title, e.body,
    'individuals', sqlc.arg(recipient_group)::TEXT, 'published', date_trunc('milliseconds', NOW()),
    sqlc.arg(link_path)::TEXT, e.dedupe_key
FROM (
    SELECT
        unnest(sqlc.arg(dedupe_keys)::TEXT[]) AS dedupe_key,
        unnest(sqlc.arg(titles)::TEXT[]) AS title,
        unnest(sqlc.arg(bodies)::TEXT[]) AS body
) AS e
ON CONFLICT (institution_id, dedupe_key) WHERE dedupe_key <> '' DO UPDATE
SET kind = EXCLUDED.kind,
    category = EXCLUDED.category,
    priority = EXCLUDED.priority,
    title = EXCLUDED.title,
    body = EXCLUDED.body,
    audience_type = EXCLUDED.audience_type,
    recipient_group = EXCLUDED.recipient_group,
    link_path = EXCLUDED.link_path,
    author_user_id = EXCLUDED.author_user_id,
    publish_at = CASE WHEN announcements.status = 'archived' THEN EXCLUDED.publish_at ELSE announcements.publish_at END,
    status = 'published',
    archived_at = NULL,
    expires_at = NULL,
    pinned = FALSE,
    updated_at = NOW()
RETURNING id, dedupe_key,
    COALESCE((SELECT prior.status FROM prior WHERE prior.dedupe_key = announcements.dedupe_key), '')::TEXT AS prior_status;

-- A revived alert is news again: who read it before is forgotten
-- name: ClearNotificationReceipts :exec
DELETE FROM notification_receipts
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND announcement_id = ANY (sqlc.arg(announcement_ids)::BIGINT[]);

-- Brings an automated alert back to the top of feeds as news: published now
-- (to the millisecond), so neither a receipt nor "mark all as read" covers it.
-- With ClearNotificationReceipts, for an alert whose substance changed (a
-- booking moved or cancelled).
-- name: RepublishAnnouncement :exec
UPDATE announcements
SET publish_at = date_trunc('milliseconds', NOW()), updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND id = sqlc.arg(id)::BIGINT
  AND status = 'published';

-- Retracts automated alerts (results withdrawn, an absence corrected)
-- name: ArchiveDedupedAnnouncements :exec
UPDATE announcements
SET status = 'archived', archived_at = NOW(), pinned = FALSE, updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND dedupe_key = ANY (sqlc.arg(dedupe_keys)::TEXT[])
  AND dedupe_key <> ''
  AND status <> 'archived';

-- Which of the students were marked absent in a section on a day, in any
-- register of it (the day's or a period's), with their names
-- name: ListAbsentStudentsOnDate :many
SELECT s.id, u.full_name
FROM students s
JOIN users u ON u.id = s.user_id
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.id = ANY (sqlc.arg(student_ids)::BIGINT[])
  AND EXISTS (
      SELECT 1 FROM attendance_records ar
      WHERE ar.institution_id = s.institution_id
        AND ar.section_id = sqlc.arg(section_id)::BIGINT
        AND ar.student_id = s.id
        AND ar.date = sqlc.arg(date)::DATE
        AND ar.status = 'absent'
  )
ORDER BY s.id;
