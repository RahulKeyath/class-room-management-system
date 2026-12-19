-- ============================================================
-- homework.sql — sqlc queries for homework, submissions, learning
-- resources and the files they hold
-- ============================================================
--
-- Who an assignment or resource is for is worked out when a learner reads,
-- never stored per learner (as announcements and bookings). A learner is one
-- student record: the account's own, or a guardian's ward, resolved by the
-- service from the account's links before any of these run. The reads that
-- need it share these blocks, copied verbatim between their markers;
-- homework_test.go fails if the copies drift apart.
--
--   homework_learner_scope: the learner, resolved once: its grades and
--     sections (where it is placed, and every active class it is enrolled
--     in). An inactive learner has no row, so nothing is visible to it.
--   homework_assignment_candidates / homework_resource_candidates: the ids
--     that may concern it, each arm an index range of the targets' lookup
--     index, the learner's ids passed as scalar subqueries.
--   homework_assignment_eligibility / homework_resource_eligibility: the
--     exact rule for one row. Drafts and archived items are never a
--     learner's.
--   homework_learner_state: where the learner stands with an assignment,
--     which the feed filters on and the summary counts.
--   homework_assignment_columns / homework_resource_columns /
--     homework_submission_columns: an item as every list and detail returns
--     it, so their rows convert into one another.
--   homework_roster: the learners an assignment expects (its targets'
--     active learners) and anyone who handed something in, with where each
--     stands.

-- ── Files ──────────────────────────────────────────────────────

-- Serializes the institution's uploads for the rest of the transaction, so
-- two cannot both pass the quota check
-- name: LockInstitutionUploads :exec
SELECT pg_advisory_xact_lock(1029, sqlc.arg(institution_id)::INT);

-- The bytes an institution's live files hold (index only)
-- name: GetInstitutionLiveBytes :one
SELECT COALESCE(SUM(f.byte_size), 0)::BIGINT AS live_bytes
FROM file_objects f
WHERE f.institution_id = sqlc.arg(institution_id)::INT
  AND f.status IN ('pending', 'attached');

-- name: CreatePendingFileObject :one
INSERT INTO file_objects (
    institution_id, uploaded_by_user_id, storage_key, original_name, mime_type,
    byte_size, sha256_hex, status, expires_at
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(uploaded_by_user_id)::BIGINT, sqlc.arg(storage_key)::TEXT,
    sqlc.arg(original_name)::TEXT, sqlc.arg(mime_type)::TEXT, sqlc.arg(byte_size)::BIGINT,
    sqlc.arg(sha256_hex)::TEXT, 'pending', sqlc.arg(expires_at)::TIMESTAMPTZ
)
RETURNING id, original_name, mime_type, byte_size, sha256_hex, status, expires_at, created_at;

-- Pending uploads nothing claimed in time, locked for purging (skipping any
-- a concurrent purge or attach holds)
-- name: ListExpiredPendingFiles :many
SELECT f.id
FROM file_objects f
WHERE f.institution_id = sqlc.arg(institution_id)::INT
  AND f.status = 'pending'
  AND f.expires_at < sqlc.arg(now_at)::TIMESTAMPTZ
ORDER BY f.expires_at
LIMIT sqlc.arg(row_limit)::INT
FOR UPDATE SKIP LOCKED;

-- The files about to be attached, locked until the change commits: the
-- service checks each is a pending upload of the actor's, or already this
-- owner's
-- name: GetFileObjectsForUpdate :many
SELECT f.id, f.status, f.owner_kind, f.owner_id, f.uploaded_by_user_id, f.original_name, f.mime_type, f.byte_size
FROM file_objects f
WHERE f.institution_id = sqlc.arg(institution_id)::INT
  AND f.id = ANY (sqlc.arg(ids)::BIGINT[])
ORDER BY f.id
FOR UPDATE;

-- name: AttachFileObjects :execrows
UPDATE file_objects
SET status = 'attached', owner_kind = sqlc.arg(owner_kind)::TEXT, owner_id = sqlc.arg(owner_id)::BIGINT, expires_at = NULL
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND id = ANY (sqlc.arg(ids)::BIGINT[])
  AND status = 'pending';

-- Files no longer referenced: their bytes are deleted once the change
-- commits, then their rows (DeleteFileObjectRows)
-- name: MarkFileObjectsDeleted :many
UPDATE file_objects
SET status = 'deleted', expires_at = NULL
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND id = ANY (sqlc.arg(ids)::BIGINT[])
  AND status <> 'deleted'
RETURNING id, storage_key;

-- name: DeleteFileObjectRows :exec
DELETE FROM file_objects
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND id = ANY (sqlc.arg(ids)::BIGINT[])
  AND status = 'deleted';

-- An upload whose row could not be written: removed with its bytes
-- name: DeleteFileObjectRow :exec
DELETE FROM file_objects
WHERE institution_id = sqlc.arg(institution_id)::INT AND id = sqlc.arg(id)::BIGINT;

-- The files an assignment holds: its own, and those of its submissions
-- name: ListAssignmentOwnedFileIDs :many
SELECT f.id
FROM file_objects f
WHERE f.institution_id = sqlc.arg(institution_id)::INT
  AND f.status = 'attached'
  AND (
      (f.owner_kind = 'assignment' AND f.owner_id = sqlc.arg(assignment_id)::BIGINT)
      OR (f.owner_kind = 'submission' AND f.owner_id IN (
          SELECT s.id FROM homework_submissions s
          WHERE s.institution_id = sqlc.arg(institution_id)::INT AND s.assignment_id = sqlc.arg(assignment_id)::BIGINT))
  );

-- One file with what it is attached to, for deciding who may download it.
-- An owner counts only while it still references the file.
-- name: GetFileObjectDownloadContext :one
SELECT
    f.id, f.status, f.owner_kind, f.uploaded_by_user_id, f.storage_key, f.original_name, f.mime_type, f.byte_size,
    COALESCE(a.id, sa.id, 0)::BIGINT AS assignment_id,
    COALESCE(a.status, sa.status, '')::TEXT AS assignment_status,
    COALESCE(a.created_by_user_id, sa.created_by_user_id, 0)::BIGINT AS assignment_author_id,
    COALESCE(sub.id, 0)::BIGINT AS submission_id,
    COALESCE(sub.student_id, 0)::BIGINT AS submission_student_id,
    COALESCE(st.user_id, 0)::BIGINT AS submission_student_user_id,
    COALESCE(r.id, 0)::BIGINT AS resource_id,
    COALESCE(r.status, '')::TEXT AS resource_status,
    COALESCE(r.audience_type, '')::TEXT AS resource_audience,
    COALESCE(r.created_by_user_id, 0)::BIGINT AS resource_author_id
FROM file_objects f
LEFT JOIN homework_assignments a
    ON f.owner_kind = 'assignment' AND a.id = f.owner_id AND a.institution_id = f.institution_id
    AND EXISTS (SELECT 1 FROM homework_assignment_attachments x
                WHERE x.institution_id = f.institution_id AND x.assignment_id = a.id AND x.file_object_id = f.id)
LEFT JOIN homework_submissions sub
    ON f.owner_kind = 'submission' AND sub.id = f.owner_id AND sub.institution_id = f.institution_id
    AND EXISTS (SELECT 1 FROM homework_submission_attachments x
                WHERE x.institution_id = f.institution_id AND x.submission_id = sub.id AND x.file_object_id = f.id)
LEFT JOIN homework_assignments sa ON sa.id = sub.assignment_id AND sa.institution_id = sub.institution_id
LEFT JOIN students st ON st.id = sub.student_id AND st.institution_id = sub.institution_id
LEFT JOIN learning_resources r
    ON f.owner_kind = 'resource' AND r.id = f.owner_id AND r.institution_id = f.institution_id AND r.file_object_id = f.id
WHERE f.id = sqlc.arg(id)::BIGINT AND f.institution_id = sqlc.arg(institution_id)::INT;

-- ── Learners ───────────────────────────────────────────────────

-- The account's own active student record, if it is a learner
-- name: GetActiveStudentByUser :one
SELECT s.id, u.full_name, COALESCE(c.name, '')::TEXT AS class_name
FROM students s
JOIN users u ON u.id = s.user_id
LEFT JOIN classes c ON c.id = s.section_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT
  AND s.institution_id = sqlc.arg(institution_id)::INT
  AND s.enrollment_status = 'active';

-- A guardian's active wards, primary links first
-- name: ListHomeworkWards :many
SELECT s.id AS student_id, u.full_name, COALESCE(c.name, '')::TEXT AS class_name
FROM guardians g
JOIN student_guardians sg ON sg.guardian_id = g.id
JOIN students s ON s.id = sg.student_id AND s.institution_id = g.institution_id AND s.enrollment_status = 'active'
JOIN users u ON u.id = s.user_id
LEFT JOIN classes c ON c.id = s.section_id
WHERE g.user_id = sqlc.arg(user_id)::BIGINT
  AND g.institution_id = sqlc.arg(institution_id)::INT
ORDER BY sg.is_primary DESC, u.full_name, s.id
LIMIT 50;

-- Whether the account is a linked guardian of the student
-- name: IsGuardianOfStudent :one
SELECT EXISTS (
    SELECT 1
    FROM guardians g
    JOIN student_guardians sg ON sg.guardian_id = g.id
    WHERE g.user_id = sqlc.arg(user_id)::BIGINT
      AND g.institution_id = sqlc.arg(institution_id)::INT
      AND sg.student_id = sqlc.arg(student_id)::BIGINT
)::BOOLEAN AS linked;

-- ── Assignments ────────────────────────────────────────────────

-- name: CreateHomeworkAssignment :one
INSERT INTO homework_assignments (
    institution_id, academic_term_id, course_id, title, instructions, assignment_type, audience_type,
    due_at, utc_offset_minutes, allow_late_submissions, late_cutoff_at, submission_mode, max_marks,
    status, published_at, created_by_user_id
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.narg(academic_term_id)::INT, sqlc.arg(course_id)::INT,
    sqlc.arg(title)::TEXT, sqlc.arg(instructions)::TEXT, sqlc.arg(assignment_type)::TEXT,
    sqlc.arg(audience_type)::TEXT, sqlc.arg(due_at)::TIMESTAMPTZ, sqlc.arg(utc_offset_minutes)::INT,
    sqlc.arg(allow_late_submissions)::BOOLEAN, sqlc.narg(late_cutoff_at)::TIMESTAMPTZ,
    sqlc.arg(submission_mode)::TEXT, (sqlc.narg(max_marks)::FLOAT8)::NUMERIC(6, 2), sqlc.arg(status)::TEXT,
    CASE WHEN sqlc.arg(status)::TEXT = 'published' THEN NOW() END, sqlc.arg(created_by_user_id)::BIGINT
)
RETURNING id;

-- name: GetHomeworkAssignmentByID :one
SELECT
    -- shared:homework_assignment_columns:begin
    a.id, a.title, a.instructions, a.assignment_type, a.audience_type,
    a.course_id, co.name::TEXT AS course_name, co.code::TEXT AS course_code, a.academic_term_id,
    a.due_at, a.utc_offset_minutes::INT AS utc_offset_minutes, a.allow_late_submissions, a.late_cutoff_at,
    a.submission_mode, a.max_marks, a.status, a.published_at,
    a.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, a.created_at, a.updated_at
    -- shared:homework_assignment_columns:end
FROM homework_assignments a
JOIN courses co ON co.id = a.course_id
LEFT JOIN users cu ON cu.id = a.created_by_user_id
WHERE a.id = sqlc.arg(id)::BIGINT AND a.institution_id = sqlc.arg(institution_id)::INT;

-- An assignment about to change, locked until the change commits
-- name: GetHomeworkAssignmentForUpdate :one
SELECT a.id, a.title, a.course_id, a.audience_type, a.due_at, a.utc_offset_minutes::INT AS utc_offset_minutes,
       a.allow_late_submissions, a.late_cutoff_at, a.submission_mode, a.max_marks,
       a.status, a.published_at, a.created_by_user_id
FROM homework_assignments a
WHERE a.id = sqlc.arg(id)::BIGINT AND a.institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- An assignment a learner is handing work in to: shared, so submissions run
-- side by side while closing, editing or deleting it waits for them
-- name: GetHomeworkAssignmentForSubmission :one
SELECT a.id, a.title, a.status, a.due_at, a.allow_late_submissions, a.late_cutoff_at, a.submission_mode,
       a.created_by_user_id
FROM homework_assignments a
WHERE a.id = sqlc.arg(id)::BIGINT AND a.institution_id = sqlc.arg(institution_id)::INT
FOR SHARE;

-- name: UpdateHomeworkAssignment :exec
UPDATE homework_assignments
SET academic_term_id = sqlc.narg(academic_term_id)::INT,
    course_id = sqlc.arg(course_id)::INT,
    title = sqlc.arg(title)::TEXT,
    instructions = sqlc.arg(instructions)::TEXT,
    assignment_type = sqlc.arg(assignment_type)::TEXT,
    audience_type = sqlc.arg(audience_type)::TEXT,
    due_at = sqlc.arg(due_at)::TIMESTAMPTZ,
    utc_offset_minutes = sqlc.arg(utc_offset_minutes)::INT,
    allow_late_submissions = sqlc.arg(allow_late_submissions)::BOOLEAN,
    late_cutoff_at = sqlc.narg(late_cutoff_at)::TIMESTAMPTZ,
    submission_mode = sqlc.arg(submission_mode)::TEXT,
    max_marks = (sqlc.narg(max_marks)::FLOAT8)::NUMERIC(6, 2),
    status = sqlc.arg(status)::TEXT,
    published_at = CASE WHEN sqlc.arg(status)::TEXT = 'published' THEN COALESCE(published_at, NOW()) ELSE published_at END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: SetHomeworkAssignmentStatus :exec
UPDATE homework_assignments
SET status = sqlc.arg(status)::TEXT,
    published_at = CASE WHEN sqlc.arg(status)::TEXT = 'published' THEN COALESCE(published_at, NOW()) ELSE published_at END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: DeleteHomeworkAssignment :execrows
DELETE FROM homework_assignments
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- How much work has been handed in to an assignment (drafts are not)
-- name: CountHandedInSubmissions :one
SELECT COUNT(*)::BIGINT
FROM homework_submissions s
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.assignment_id = sqlc.arg(assignment_id)::BIGINT
  AND s.status <> 'draft';

-- An assignment's submissions, whose feedback alerts go with it
-- name: ListAssignmentSubmissionIDs :many
SELECT s.id
FROM homework_submissions s
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.assignment_id = sqlc.arg(assignment_id)::BIGINT
ORDER BY s.id;

-- name: DeleteAssignmentTargets :exec
DELETE FROM homework_assignment_targets
WHERE assignment_id = sqlc.arg(assignment_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- Selectors of one assignment: arrays of equal length, unnested side by side
-- name: InsertAssignmentTargetsBatch :exec
INSERT INTO homework_assignment_targets (assignment_id, institution_id, target_type, target_id)
SELECT sqlc.arg(assignment_id)::BIGINT, sqlc.arg(institution_id)::INT, t.target_type, t.target_id
FROM (
    SELECT
        unnest(sqlc.arg(target_types)::TEXT[]) AS target_type,
        unnest(sqlc.arg(target_ids)::BIGINT[]) AS target_id
) AS t
ON CONFLICT (assignment_id, target_type, target_id) DO NOTHING;

-- name: ListAssignmentTargets :many
SELECT target_type, target_id
FROM homework_assignment_targets
WHERE assignment_id = sqlc.arg(assignment_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
ORDER BY target_type, target_id;

-- The selectors of a page of assignments with what they name, in one query
-- name: ListAssignmentTargetLabelsByIDs :many
SELECT
    t.assignment_id, t.target_type, t.target_id,
    COALESCE(CASE t.target_type
        WHEN 'grade' THEN g.name
        WHEN 'section' THEN cl.name
        WHEN 'student' THEN su.full_name
    END, '')::TEXT AS label
FROM homework_assignment_targets t
LEFT JOIN grades g ON t.target_type = 'grade' AND g.id = t.target_id AND g.institution_id = t.institution_id
LEFT JOIN classes cl ON t.target_type = 'section' AND cl.id = t.target_id AND cl.institution_id = t.institution_id
LEFT JOIN students s ON t.target_type = 'student' AND s.id = t.target_id AND s.institution_id = t.institution_id
LEFT JOIN users su ON su.id = s.user_id
WHERE t.institution_id = sqlc.arg(institution_id)::INT
  AND t.assignment_id = ANY (sqlc.arg(assignment_ids)::BIGINT[])
ORDER BY t.assignment_id, t.target_type, label, t.target_id;

-- name: DeleteAssignmentAttachments :exec
DELETE FROM homework_assignment_attachments
WHERE assignment_id = sqlc.arg(assignment_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- An assignment's attachments in order (file ids 0 for links)
-- name: InsertAssignmentAttachmentsBatch :exec
INSERT INTO homework_assignment_attachments (
    assignment_id, institution_id, file_object_id, attachment_type, label, external_url, sort_order
)
SELECT sqlc.arg(assignment_id)::BIGINT, sqlc.arg(institution_id)::INT, NULLIF(x.file_object_id, 0),
       x.attachment_type, x.label, x.external_url, x.sort_order
FROM (
    SELECT
        unnest(sqlc.arg(file_object_ids)::BIGINT[]) AS file_object_id,
        unnest(sqlc.arg(attachment_types)::TEXT[]) AS attachment_type,
        unnest(sqlc.arg(labels)::TEXT[]) AS label,
        unnest(sqlc.arg(external_urls)::TEXT[]) AS external_url,
        unnest(sqlc.arg(sort_orders)::INT[]) AS sort_order
) AS x;

-- The attachments of a page of assignments, with their files, in one query
-- name: ListAssignmentAttachmentsByIDs :many
SELECT x.id, x.assignment_id, x.attachment_type, x.label, x.external_url, x.sort_order,
       x.file_object_id, COALESCE(f.original_name, '')::TEXT AS file_name,
       COALESCE(f.mime_type, '')::TEXT AS mime_type, COALESCE(f.byte_size, 0)::BIGINT AS byte_size
FROM homework_assignment_attachments x
LEFT JOIN file_objects f ON f.id = x.file_object_id AND f.institution_id = x.institution_id
WHERE x.institution_id = sqlc.arg(institution_id)::INT
  AND x.assignment_id = ANY (sqlc.arg(assignment_ids)::BIGINT[])
ORDER BY x.assignment_id, x.sort_order, x.id;

-- How the work handed in to each of a page of assignments stands
-- name: ListAssignmentSubmissionCountsByIDs :many
SELECT s.assignment_id,
       COUNT(*) FILTER (WHERE s.status <> 'draft')::BIGINT AS handed_in,
       COUNT(*) FILTER (WHERE s.status IN ('submitted', 'resubmitted'))::BIGINT AS to_grade,
       COUNT(*) FILTER (WHERE s.status <> 'draft' AND s.is_late)::BIGINT AS late,
       COUNT(*) FILTER (WHERE s.status = 'returned')::BIGINT AS returned,
       COUNT(*) FILTER (WHERE s.status = 'graded')::BIGINT AS graded
FROM homework_submissions s
WHERE s.institution_id = sqlc.arg(institution_id)::INT
  AND s.assignment_id = ANY (sqlc.arg(assignment_ids)::BIGINT[])
GROUP BY s.assignment_id;

-- The homework board, latest due first, cut on (due_at, id). Archived
-- assignments only when asked for by status; drafts their author's, unless
-- all_drafts (homework.manage); created_by holds an account to its own.
-- name: ListAssignmentsCursor :many
SELECT
    -- shared:homework_assignment_columns:begin
    a.id, a.title, a.instructions, a.assignment_type, a.audience_type,
    a.course_id, co.name::TEXT AS course_name, co.code::TEXT AS course_code, a.academic_term_id,
    a.due_at, a.utc_offset_minutes::INT AS utc_offset_minutes, a.allow_late_submissions, a.late_cutoff_at,
    a.submission_mode, a.max_marks, a.status, a.published_at,
    a.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, a.created_at, a.updated_at
    -- shared:homework_assignment_columns:end
FROM homework_assignments a
JOIN courses co ON co.id = a.course_id
LEFT JOIN users cu ON cu.id = a.created_by_user_id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND ((sqlc.arg(status)::TEXT = '' AND a.status <> 'archived') OR a.status = sqlc.arg(status)::TEXT)
  AND (a.status <> 'draft' OR sqlc.arg(all_drafts)::BOOLEAN OR a.created_by_user_id = sqlc.arg(actor_user_id)::BIGINT)
  AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR a.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
  AND (sqlc.narg(course_id)::INT IS NULL OR a.course_id = sqlc.narg(course_id)::INT)
  AND (sqlc.narg(section_id)::BIGINT IS NULL OR EXISTS (
      SELECT 1 FROM homework_assignment_targets t
      WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
        AND t.target_type = 'section' AND t.target_id = sqlc.narg(section_id)::BIGINT))
  AND (NOT sqlc.arg(needs_grading)::BOOLEAN OR EXISTS (
      SELECT 1 FROM homework_submissions s
      WHERE s.institution_id = a.institution_id AND s.assignment_id = a.id AND s.status IN ('submitted', 'resubmitted')))
  AND a.due_at >= COALESCE(sqlc.narg(due_from)::TIMESTAMPTZ, '-infinity')
  AND a.due_at <= COALESCE(sqlc.narg(due_to)::TIMESTAMPTZ, 'infinity')
  AND (sqlc.arg(search)::TEXT = '' OR a.title ILIKE sqlc.arg(search)::TEXT OR co.name ILIKE sqlc.arg(search)::TEXT)
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (a.due_at, a.id) < (sqlc.arg(after_due_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY a.due_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- A learner's homework, each with where the learner stands with it (its
-- submission, if any), filtered by state, soonest due first (ascending) or
-- latest due first, cut on (due_at, id)
-- name: ListMyAssignmentsCursor :many
WITH
-- shared:homework_learner_scope:begin
learner AS MATERIALIZED (
    SELECT
        s.id AS student_id,
        array_remove(array_append(se.grade_ids, COALESCE(s.grade_id, c.grade_id)::BIGINT), NULL)::BIGINT[] AS grade_ids,
        array_remove(array_append(se.section_ids, s.section_id), NULL)::BIGINT[] AS section_ids
    FROM students s
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
        WHERE ce.student_id = s.user_id
    ) se
    WHERE s.id = sqlc.arg(student_id)::BIGINT
      AND s.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
)
-- shared:homework_learner_scope:end
,
-- shared:homework_assignment_candidates:begin
assignment_candidates AS (
    SELECT t.assignment_id AS id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_assignment_candidates:end
,
feed AS (
    SELECT
        -- shared:homework_assignment_columns:begin
        a.id, a.title, a.instructions, a.assignment_type, a.audience_type,
        a.course_id, co.name::TEXT AS course_name, co.code::TEXT AS course_code, a.academic_term_id,
        a.due_at, a.utc_offset_minutes::INT AS utc_offset_minutes, a.allow_late_submissions, a.late_cutoff_at,
        a.submission_mode, a.max_marks, a.status, a.published_at,
        a.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, a.created_at, a.updated_at
        -- shared:homework_assignment_columns:end
        ,
        COALESCE(sub.id, 0)::BIGINT AS submission_id,
        COALESCE(sub.status, '')::TEXT AS submission_status,
        sub.submitted_at AS submission_submitted_at,
        COALESCE(sub.is_late, FALSE)::BOOLEAN AS submission_is_late,
        sub.marks_awarded AS submission_marks,
        (COALESCE(sub.teacher_feedback, '') <> '')::BOOLEAN AS submission_has_feedback,
        COALESCE(sub.attempt_count, 0)::INT AS submission_attempts,
        -- shared:homework_learner_state:begin
        (CASE
            WHEN a.submission_mode = 'no_submission' THEN 'info'
            WHEN sub.status = 'graded' THEN 'graded'
            WHEN sub.status = 'returned' THEN 'returned'
            WHEN sub.status IN ('submitted', 'resubmitted') THEN 'submitted'
            WHEN a.status = 'closed' OR a.due_at < sqlc.arg(now_at)::TIMESTAMPTZ THEN 'overdue'
            ELSE 'pending'
        END)::TEXT AS learner_state
        -- shared:homework_learner_state:end
    FROM assignment_candidates cand
    JOIN homework_assignments a ON a.id = cand.id AND a.institution_id = sqlc.arg(institution_id)::INT
    JOIN courses co ON co.id = a.course_id
    LEFT JOIN users cu ON cu.id = a.created_by_user_id
    CROSS JOIN learner lr
    LEFT JOIN homework_submissions sub
        ON sub.institution_id = a.institution_id AND sub.assignment_id = a.id AND sub.student_id = lr.student_id
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      -- shared:homework_assignment_eligibility:begin
      AND a.status IN ('published', 'closed')
      AND (
          (a.audience_type = 'sections' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
          OR (a.audience_type = 'grades' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
          OR (a.audience_type = 'individuals' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'student' AND t.target_id = lr.student_id))
      )
      -- shared:homework_assignment_eligibility:end
      AND (sqlc.narg(course_id)::INT IS NULL OR a.course_id = sqlc.narg(course_id)::INT)
      AND (sqlc.arg(search)::TEXT = '' OR a.title ILIKE sqlc.arg(search)::TEXT OR co.name ILIKE sqlc.arg(search)::TEXT)
)
SELECT f.*
FROM feed f
WHERE (cardinality(sqlc.arg(states)::TEXT[]) = 0 OR f.learner_state = ANY (sqlc.arg(states)::TEXT[]))
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (sqlc.arg(ascending)::BOOLEAN
           AND (f.due_at, f.id) > (sqlc.arg(after_due_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
       OR (NOT sqlc.arg(ascending)::BOOLEAN
           AND (f.due_at, f.id) < (sqlc.arg(after_due_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT)))
ORDER BY
    CASE WHEN sqlc.arg(ascending)::BOOLEAN THEN f.due_at END ASC,
    CASE WHEN sqlc.arg(ascending)::BOOLEAN THEN f.id END ASC,
    CASE WHEN NOT sqlc.arg(ascending)::BOOLEAN THEN f.due_at END DESC,
    CASE WHEN NOT sqlc.arg(ascending)::BOOLEAN THEN f.id END DESC
LIMIT sqlc.arg(page_limit)::INT;

-- Whether one assignment is a learner's (as ListMyAssignmentsCursor)
-- name: CheckAssignmentVisibleForLearner :one
WITH
-- shared:homework_learner_scope:begin
learner AS MATERIALIZED (
    SELECT
        s.id AS student_id,
        array_remove(array_append(se.grade_ids, COALESCE(s.grade_id, c.grade_id)::BIGINT), NULL)::BIGINT[] AS grade_ids,
        array_remove(array_append(se.section_ids, s.section_id), NULL)::BIGINT[] AS section_ids
    FROM students s
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
        WHERE ce.student_id = s.user_id
    ) se
    WHERE s.id = sqlc.arg(student_id)::BIGINT
      AND s.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
)
-- shared:homework_learner_scope:end
,
-- shared:homework_assignment_candidates:begin
assignment_candidates AS (
    SELECT t.assignment_id AS id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_assignment_candidates:end
SELECT a.id
FROM assignment_candidates cand
JOIN homework_assignments a ON a.id = cand.id
CROSS JOIN learner lr
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND a.id = sqlc.arg(assignment_id)::BIGINT
  -- shared:homework_assignment_eligibility:begin
  AND a.status IN ('published', 'closed')
  AND (
      (a.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM homework_assignment_targets t
          WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
            AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
      OR (a.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM homework_assignment_targets t
          WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
            AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
      OR (a.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM homework_assignment_targets t
          WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
            AND t.target_type = 'student' AND t.target_id = lr.student_id))
  )
  -- shared:homework_assignment_eligibility:end
;

-- ── Submissions ────────────────────────────────────────────────

-- A learner's submission to an assignment
-- name: GetSubmissionByAssignmentAndStudent :one
SELECT
    -- shared:homework_submission_columns:begin
    sub.id, sub.assignment_id, sub.student_id, COALESCE(su.full_name, '')::TEXT AS student_name,
    st.admission_number, sub.status, sub.text_response, sub.submitted_at, sub.is_late,
    sub.marks_awarded, sub.teacher_feedback, sub.graded_by_user_id,
    COALESCE(gu.full_name, '')::TEXT AS graded_by_name, sub.graded_at, sub.attempt_count,
    sub.submitted_by_user_id, sub.created_at, sub.updated_at
    -- shared:homework_submission_columns:end
FROM homework_submissions sub
JOIN students st ON st.id = sub.student_id AND st.institution_id = sub.institution_id
LEFT JOIN users su ON su.id = st.user_id
LEFT JOIN users gu ON gu.id = sub.graded_by_user_id
WHERE sub.institution_id = sqlc.arg(institution_id)::INT
  AND sub.assignment_id = sqlc.arg(assignment_id)::BIGINT
  AND sub.student_id = sqlc.arg(student_id)::BIGINT;

-- name: GetSubmissionByID :one
SELECT
    -- shared:homework_submission_columns:begin
    sub.id, sub.assignment_id, sub.student_id, COALESCE(su.full_name, '')::TEXT AS student_name,
    st.admission_number, sub.status, sub.text_response, sub.submitted_at, sub.is_late,
    sub.marks_awarded, sub.teacher_feedback, sub.graded_by_user_id,
    COALESCE(gu.full_name, '')::TEXT AS graded_by_name, sub.graded_at, sub.attempt_count,
    sub.submitted_by_user_id, sub.created_at, sub.updated_at
    -- shared:homework_submission_columns:end
FROM homework_submissions sub
JOIN students st ON st.id = sub.student_id AND st.institution_id = sub.institution_id
LEFT JOIN users su ON su.id = st.user_id
LEFT JOIN users gu ON gu.id = sub.graded_by_user_id
WHERE sub.institution_id = sqlc.arg(institution_id)::INT
  AND sub.id = sqlc.arg(id)::BIGINT;

-- A learner's submission about to change, locked until the change commits
-- name: GetSubmissionForUpdate :one
SELECT sub.id, sub.status, sub.attempt_count, sub.submitted_at, sub.is_late
FROM homework_submissions sub
WHERE sub.institution_id = sqlc.arg(institution_id)::INT
  AND sub.assignment_id = sqlc.arg(assignment_id)::BIGINT
  AND sub.student_id = sqlc.arg(student_id)::BIGINT
FOR UPDATE;

-- A submission about to be graded or returned, locked until it commits
-- name: GetSubmissionByIDForUpdate :one
SELECT sub.id, sub.assignment_id, sub.student_id, sub.status, sub.is_late
FROM homework_submissions sub
WHERE sub.institution_id = sqlc.arg(institution_id)::INT
  AND sub.id = sqlc.arg(id)::BIGINT
FOR UPDATE;

-- Writes a learner's work: its first save inserts the row; later ones (and
-- a concurrent first save) update it, never a graded one
-- name: UpsertStudentSubmission :one
INSERT INTO homework_submissions (
    institution_id, assignment_id, student_id, submitted_by_user_id, status, text_response,
    submitted_at, is_late, attempt_count
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(assignment_id)::BIGINT, sqlc.arg(student_id)::BIGINT,
    sqlc.arg(submitted_by_user_id)::BIGINT, sqlc.arg(status)::TEXT, sqlc.arg(text_response)::TEXT,
    sqlc.narg(submitted_at)::TIMESTAMPTZ, sqlc.arg(is_late)::BOOLEAN, sqlc.arg(attempt_count)::INT
)
ON CONFLICT (assignment_id, student_id) DO UPDATE
SET submitted_by_user_id = EXCLUDED.submitted_by_user_id,
    status = EXCLUDED.status,
    text_response = EXCLUDED.text_response,
    submitted_at = EXCLUDED.submitted_at,
    is_late = EXCLUDED.is_late,
    attempt_count = EXCLUDED.attempt_count,
    updated_at = NOW()
WHERE homework_submissions.status <> 'graded'
RETURNING id;

-- name: GradeOrReturnSubmission :exec
UPDATE homework_submissions
SET status = sqlc.arg(status)::TEXT,
    marks_awarded = (sqlc.narg(marks_awarded)::FLOAT8)::NUMERIC(6, 2),
    teacher_feedback = sqlc.arg(teacher_feedback)::TEXT,
    graded_by_user_id = sqlc.arg(graded_by_user_id)::BIGINT,
    graded_at = NOW(),
    updated_at = NOW()
WHERE institution_id = sqlc.arg(institution_id)::INT AND id = sqlc.arg(id)::BIGINT;

-- name: DeleteSubmissionAttachments :exec
DELETE FROM homework_submission_attachments
WHERE submission_id = sqlc.arg(submission_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: InsertSubmissionAttachmentsBatch :exec
INSERT INTO homework_submission_attachments (
    submission_id, institution_id, file_object_id, attachment_type, label, external_url, sort_order
)
SELECT sqlc.arg(submission_id)::BIGINT, sqlc.arg(institution_id)::INT, NULLIF(x.file_object_id, 0),
       x.attachment_type, x.label, x.external_url, x.sort_order
FROM (
    SELECT
        unnest(sqlc.arg(file_object_ids)::BIGINT[]) AS file_object_id,
        unnest(sqlc.arg(attachment_types)::TEXT[]) AS attachment_type,
        unnest(sqlc.arg(labels)::TEXT[]) AS label,
        unnest(sqlc.arg(external_urls)::TEXT[]) AS external_url,
        unnest(sqlc.arg(sort_orders)::INT[]) AS sort_order
) AS x;

-- The attachments of some submissions, with their files, in one query
-- name: ListSubmissionAttachmentsByIDs :many
SELECT x.id, x.submission_id, x.attachment_type, x.label, x.external_url, x.sort_order,
       x.file_object_id, COALESCE(f.original_name, '')::TEXT AS file_name,
       COALESCE(f.mime_type, '')::TEXT AS mime_type, COALESCE(f.byte_size, 0)::BIGINT AS byte_size
FROM homework_submission_attachments x
LEFT JOIN file_objects f ON f.id = x.file_object_id AND f.institution_id = x.institution_id
WHERE x.institution_id = sqlc.arg(institution_id)::INT
  AND x.submission_id = ANY (sqlc.arg(submission_ids)::BIGINT[])
ORDER BY x.submission_id, x.sort_order, x.id;

-- The learners an assignment expects, and anyone who handed work in to it,
-- by name, with where each stands, filtered by state, cut on (name, id):
--   missing (nothing handed in, or a draft), submitted (to grade), late
--   (handed in late, whatever since), returned, graded
-- name: ListAssignmentExpectedRosterCursor :many
WITH
-- shared:homework_roster:begin
tg AS MATERIALIZED (
    SELECT
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'section'), '{}')::BIGINT[] AS section_ids,
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'grade'), '{}')::BIGINT[] AS grade_ids,
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'student'), '{}')::BIGINT[] AS student_ids
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.assignment_id = sqlc.arg(assignment_id)::BIGINT
),
roster AS (
    SELECT
        s.id AS student_id, s.admission_number, COALESCE(u.full_name, '')::TEXT AS full_name,
        COALESCE(c.name, '')::TEXT AS class_name,
        COALESCE(sub.id, 0)::BIGINT AS submission_id, COALESCE(sub.status, '')::TEXT AS submission_status,
        COALESCE(sub.is_late, FALSE)::BOOLEAN AS is_late, sub.submitted_at, sub.marks_awarded,
        sub.graded_at, COALESCE(sub.attempt_count, 0)::INT AS attempt_count,
        (CASE
            WHEN sub.id IS NULL OR sub.status = 'draft' THEN 'missing'
            WHEN sub.status = 'graded' THEN 'graded'
            WHEN sub.status = 'returned' THEN 'returned'
            ELSE 'submitted'
        END)::TEXT AS roster_state
    FROM students s
    JOIN users u ON u.id = s.user_id
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN tg
    LEFT JOIN homework_submissions sub
        ON sub.institution_id = s.institution_id AND sub.assignment_id = sqlc.arg(assignment_id)::BIGINT AND sub.student_id = s.id
    WHERE s.institution_id = sqlc.arg(institution_id)::INT
      AND (
          (sub.id IS NOT NULL AND sub.status <> 'draft')
          OR (s.enrollment_status = 'active' AND (
              s.id = ANY (tg.student_ids)
              OR s.section_id = ANY (tg.section_ids)
              OR COALESCE(s.grade_id, c.grade_id)::BIGINT = ANY (tg.grade_ids)
              OR EXISTS (
                  SELECT 1
                  FROM class_enrolments ce
                  JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
                  WHERE ce.student_id = s.user_id
                    AND (ec.id = ANY (tg.section_ids) OR ec.grade_id::BIGINT = ANY (tg.grade_ids)))))
      )
)
-- shared:homework_roster:end
SELECT r.*
FROM roster r
WHERE (sqlc.arg(state)::TEXT = ''
       OR r.roster_state = sqlc.arg(state)::TEXT
       OR (sqlc.arg(state)::TEXT = 'late' AND r.is_late AND r.roster_state <> 'missing'))
  AND (sqlc.arg(search)::TEXT = '' OR r.full_name ILIKE sqlc.arg(search)::TEXT OR r.admission_number ILIKE sqlc.arg(search)::TEXT)
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (r.full_name, r.student_id) > (sqlc.arg(after_name)::TEXT, sqlc.arg(after_id)::BIGINT))
ORDER BY r.full_name, r.student_id
LIMIT sqlc.arg(page_limit)::INT;

-- The roster's figures (as ListAssignmentExpectedRosterCursor), in one query
-- name: GetAssignmentRosterSummary :one
WITH
-- shared:homework_roster:begin
tg AS MATERIALIZED (
    SELECT
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'section'), '{}')::BIGINT[] AS section_ids,
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'grade'), '{}')::BIGINT[] AS grade_ids,
        COALESCE(array_agg(t.target_id) FILTER (WHERE t.target_type = 'student'), '{}')::BIGINT[] AS student_ids
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.assignment_id = sqlc.arg(assignment_id)::BIGINT
),
roster AS (
    SELECT
        s.id AS student_id, s.admission_number, COALESCE(u.full_name, '')::TEXT AS full_name,
        COALESCE(c.name, '')::TEXT AS class_name,
        COALESCE(sub.id, 0)::BIGINT AS submission_id, COALESCE(sub.status, '')::TEXT AS submission_status,
        COALESCE(sub.is_late, FALSE)::BOOLEAN AS is_late, sub.submitted_at, sub.marks_awarded,
        sub.graded_at, COALESCE(sub.attempt_count, 0)::INT AS attempt_count,
        (CASE
            WHEN sub.id IS NULL OR sub.status = 'draft' THEN 'missing'
            WHEN sub.status = 'graded' THEN 'graded'
            WHEN sub.status = 'returned' THEN 'returned'
            ELSE 'submitted'
        END)::TEXT AS roster_state
    FROM students s
    JOIN users u ON u.id = s.user_id
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN tg
    LEFT JOIN homework_submissions sub
        ON sub.institution_id = s.institution_id AND sub.assignment_id = sqlc.arg(assignment_id)::BIGINT AND sub.student_id = s.id
    WHERE s.institution_id = sqlc.arg(institution_id)::INT
      AND (
          (sub.id IS NOT NULL AND sub.status <> 'draft')
          OR (s.enrollment_status = 'active' AND (
              s.id = ANY (tg.student_ids)
              OR s.section_id = ANY (tg.section_ids)
              OR COALESCE(s.grade_id, c.grade_id)::BIGINT = ANY (tg.grade_ids)
              OR EXISTS (
                  SELECT 1
                  FROM class_enrolments ce
                  JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
                  WHERE ce.student_id = s.user_id
                    AND (ec.id = ANY (tg.section_ids) OR ec.grade_id::BIGINT = ANY (tg.grade_ids)))))
      )
)
-- shared:homework_roster:end
SELECT
    COUNT(*)::BIGINT AS expected_count,
    COUNT(*) FILTER (WHERE r.roster_state = 'submitted')::BIGINT AS submitted_count,
    COUNT(*) FILTER (WHERE r.is_late AND r.roster_state <> 'missing')::BIGINT AS late_count,
    COUNT(*) FILTER (WHERE r.roster_state = 'missing')::BIGINT AS missing_count,
    COUNT(*) FILTER (WHERE r.roster_state = 'returned')::BIGINT AS returned_count,
    COUNT(*) FILTER (WHERE r.roster_state = 'graded')::BIGINT AS graded_count
FROM roster r;

-- ── Learning resources ─────────────────────────────────────────

-- name: CreateLearningResource :one
INSERT INTO learning_resources (
    institution_id, academic_term_id, course_id, title, description, resource_type, audience_type,
    file_object_id, external_url, pinned, status, created_by_user_id
) VALUES (
    sqlc.arg(institution_id)::INT, sqlc.narg(academic_term_id)::INT, sqlc.narg(course_id)::INT,
    sqlc.arg(title)::TEXT, sqlc.arg(description)::TEXT, sqlc.arg(resource_type)::TEXT,
    sqlc.arg(audience_type)::TEXT, sqlc.narg(file_object_id)::BIGINT, sqlc.arg(external_url)::TEXT,
    sqlc.arg(pinned)::BOOLEAN, sqlc.arg(status)::TEXT, sqlc.arg(created_by_user_id)::BIGINT
)
RETURNING id;

-- name: GetLearningResourceByID :one
SELECT
    -- shared:homework_resource_columns:begin
    r.id, r.title, r.description, r.resource_type, r.audience_type, r.course_id,
    COALESCE(co.name, '')::TEXT AS course_name, r.academic_term_id, r.file_object_id,
    COALESCE(f.original_name, '')::TEXT AS file_name, COALESCE(f.mime_type, '')::TEXT AS file_mime_type,
    COALESCE(f.byte_size, 0)::BIGINT AS file_byte_size, r.external_url, r.pinned, r.status,
    r.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, r.created_at, r.updated_at
    -- shared:homework_resource_columns:end
FROM learning_resources r
LEFT JOIN courses co ON co.id = r.course_id
LEFT JOIN file_objects f ON f.id = r.file_object_id AND f.institution_id = r.institution_id
LEFT JOIN users cu ON cu.id = r.created_by_user_id
WHERE r.id = sqlc.arg(id)::BIGINT AND r.institution_id = sqlc.arg(institution_id)::INT;

-- A resource about to change, locked until the change commits
-- name: GetLearningResourceForUpdate :one
SELECT r.id, r.title, r.course_id, r.audience_type, r.file_object_id, r.status, r.created_by_user_id
FROM learning_resources r
WHERE r.id = sqlc.arg(id)::BIGINT AND r.institution_id = sqlc.arg(institution_id)::INT
FOR UPDATE;

-- name: UpdateLearningResource :exec
UPDATE learning_resources
SET academic_term_id = sqlc.narg(academic_term_id)::INT,
    course_id = sqlc.narg(course_id)::INT,
    title = sqlc.arg(title)::TEXT,
    description = sqlc.arg(description)::TEXT,
    resource_type = sqlc.arg(resource_type)::TEXT,
    audience_type = sqlc.arg(audience_type)::TEXT,
    file_object_id = sqlc.narg(file_object_id)::BIGINT,
    external_url = sqlc.arg(external_url)::TEXT,
    pinned = sqlc.arg(pinned)::BOOLEAN,
    status = sqlc.arg(status)::TEXT,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: SetLearningResourceStatus :exec
UPDATE learning_resources
SET status = sqlc.arg(status)::TEXT, pinned = sqlc.arg(pinned)::BOOLEAN, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: DeleteLearningResource :execrows
DELETE FROM learning_resources
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: DeleteResourceTargets :exec
DELETE FROM learning_resource_targets
WHERE resource_id = sqlc.arg(resource_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: InsertResourceTargetsBatch :exec
INSERT INTO learning_resource_targets (resource_id, institution_id, target_type, target_id)
SELECT sqlc.arg(resource_id)::BIGINT, sqlc.arg(institution_id)::INT, t.target_type, t.target_id
FROM (
    SELECT
        unnest(sqlc.arg(target_types)::TEXT[]) AS target_type,
        unnest(sqlc.arg(target_ids)::BIGINT[]) AS target_id
) AS t
ON CONFLICT (resource_id, target_type, target_id) DO NOTHING;

-- name: ListResourceTargets :many
SELECT target_type, target_id
FROM learning_resource_targets
WHERE resource_id = sqlc.arg(resource_id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
ORDER BY target_type, target_id;

-- name: ListResourceTargetLabelsByIDs :many
SELECT
    t.resource_id, t.target_type, t.target_id,
    COALESCE(CASE t.target_type
        WHEN 'grade' THEN g.name
        WHEN 'section' THEN cl.name
        WHEN 'student' THEN su.full_name
    END, '')::TEXT AS label
FROM learning_resource_targets t
LEFT JOIN grades g ON t.target_type = 'grade' AND g.id = t.target_id AND g.institution_id = t.institution_id
LEFT JOIN classes cl ON t.target_type = 'section' AND cl.id = t.target_id AND cl.institution_id = t.institution_id
LEFT JOIN students s ON t.target_type = 'student' AND s.id = t.target_id AND s.institution_id = t.institution_id
LEFT JOIN users su ON su.id = s.user_id
WHERE t.institution_id = sqlc.arg(institution_id)::INT
  AND t.resource_id = ANY (sqlc.arg(resource_ids)::BIGINT[])
ORDER BY t.resource_id, t.target_type, label, t.target_id;

-- The resource library, pinned first then newest, cut on (pinned,
-- created_at, id). Archived ones only when asked for by status; drafts their
-- author's, unless all_drafts; created_by holds an account to its own.
-- name: ListResourcesCursor :many
SELECT
    -- shared:homework_resource_columns:begin
    r.id, r.title, r.description, r.resource_type, r.audience_type, r.course_id,
    COALESCE(co.name, '')::TEXT AS course_name, r.academic_term_id, r.file_object_id,
    COALESCE(f.original_name, '')::TEXT AS file_name, COALESCE(f.mime_type, '')::TEXT AS file_mime_type,
    COALESCE(f.byte_size, 0)::BIGINT AS file_byte_size, r.external_url, r.pinned, r.status,
    r.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, r.created_at, r.updated_at
    -- shared:homework_resource_columns:end
FROM learning_resources r
LEFT JOIN courses co ON co.id = r.course_id
LEFT JOIN file_objects f ON f.id = r.file_object_id AND f.institution_id = r.institution_id
LEFT JOIN users cu ON cu.id = r.created_by_user_id
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND ((sqlc.arg(status)::TEXT = '' AND r.status <> 'archived') OR r.status = sqlc.arg(status)::TEXT)
  AND (r.status <> 'draft' OR sqlc.arg(all_drafts)::BOOLEAN OR r.created_by_user_id = sqlc.arg(actor_user_id)::BIGINT)
  AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR r.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
  AND (sqlc.narg(course_id)::INT IS NULL OR r.course_id = sqlc.narg(course_id)::INT)
  AND (sqlc.arg(resource_type)::TEXT = '' OR r.resource_type = sqlc.arg(resource_type)::TEXT)
  AND (NOT sqlc.arg(pinned_only)::BOOLEAN OR r.pinned)
  AND (sqlc.arg(search)::TEXT = '' OR r.title ILIKE sqlc.arg(search)::TEXT OR r.description ILIKE sqlc.arg(search)::TEXT)
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (r.pinned, r.created_at, r.id) < (sqlc.arg(after_pinned)::BOOLEAN, sqlc.arg(after_created_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY r.pinned DESC, r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- The resources shared with a learner (as ListResourcesCursor's order)
-- name: ListMyResourcesCursor :many
WITH
-- shared:homework_learner_scope:begin
learner AS MATERIALIZED (
    SELECT
        s.id AS student_id,
        array_remove(array_append(se.grade_ids, COALESCE(s.grade_id, c.grade_id)::BIGINT), NULL)::BIGINT[] AS grade_ids,
        array_remove(array_append(se.section_ids, s.section_id), NULL)::BIGINT[] AS section_ids
    FROM students s
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
        WHERE ce.student_id = s.user_id
    ) se
    WHERE s.id = sqlc.arg(student_id)::BIGINT
      AND s.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
)
-- shared:homework_learner_scope:end
,
-- shared:homework_resource_candidates:begin
resource_candidates AS (
    SELECT r.id
    FROM learning_resources r
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      AND r.status = 'published' AND r.audience_type = 'school'
      AND EXISTS (SELECT 1 FROM learner)
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_resource_candidates:end
SELECT
    -- shared:homework_resource_columns:begin
    r.id, r.title, r.description, r.resource_type, r.audience_type, r.course_id,
    COALESCE(co.name, '')::TEXT AS course_name, r.academic_term_id, r.file_object_id,
    COALESCE(f.original_name, '')::TEXT AS file_name, COALESCE(f.mime_type, '')::TEXT AS file_mime_type,
    COALESCE(f.byte_size, 0)::BIGINT AS file_byte_size, r.external_url, r.pinned, r.status,
    r.created_by_user_id, COALESCE(cu.full_name, '')::TEXT AS created_by_name, r.created_at, r.updated_at
    -- shared:homework_resource_columns:end
FROM resource_candidates cand
JOIN learning_resources r ON r.id = cand.id AND r.institution_id = sqlc.arg(institution_id)::INT
LEFT JOIN courses co ON co.id = r.course_id
LEFT JOIN file_objects f ON f.id = r.file_object_id AND f.institution_id = r.institution_id
LEFT JOIN users cu ON cu.id = r.created_by_user_id
CROSS JOIN learner lr
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  -- shared:homework_resource_eligibility:begin
  AND r.status = 'published'
  AND (
      r.audience_type = 'school'
      OR (r.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
      OR (r.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
      OR (r.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'student' AND t.target_id = lr.student_id))
  )
  -- shared:homework_resource_eligibility:end
  AND (sqlc.narg(course_id)::INT IS NULL OR r.course_id = sqlc.narg(course_id)::INT)
  AND (sqlc.arg(resource_type)::TEXT = '' OR r.resource_type = sqlc.arg(resource_type)::TEXT)
  AND (sqlc.arg(search)::TEXT = '' OR r.title ILIKE sqlc.arg(search)::TEXT OR r.description ILIKE sqlc.arg(search)::TEXT)
  AND (NOT sqlc.arg(has_cursor)::BOOLEAN
       OR (r.pinned, r.created_at, r.id) < (sqlc.arg(after_pinned)::BOOLEAN, sqlc.arg(after_created_at)::TIMESTAMPTZ, sqlc.arg(after_id)::BIGINT))
ORDER BY r.pinned DESC, r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_limit)::INT;

-- Whether one resource is shared with a learner (as ListMyResourcesCursor)
-- name: CheckResourceVisibleForLearner :one
WITH
-- shared:homework_learner_scope:begin
learner AS MATERIALIZED (
    SELECT
        s.id AS student_id,
        array_remove(array_append(se.grade_ids, COALESCE(s.grade_id, c.grade_id)::BIGINT), NULL)::BIGINT[] AS grade_ids,
        array_remove(array_append(se.section_ids, s.section_id), NULL)::BIGINT[] AS section_ids
    FROM students s
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
        WHERE ce.student_id = s.user_id
    ) se
    WHERE s.id = sqlc.arg(student_id)::BIGINT
      AND s.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
)
-- shared:homework_learner_scope:end
,
-- shared:homework_resource_candidates:begin
resource_candidates AS (
    SELECT r.id
    FROM learning_resources r
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      AND r.status = 'published' AND r.audience_type = 'school'
      AND EXISTS (SELECT 1 FROM learner)
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_resource_candidates:end
SELECT r.id
FROM resource_candidates cand
JOIN learning_resources r ON r.id = cand.id
CROSS JOIN learner lr
WHERE r.institution_id = sqlc.arg(institution_id)::INT
  AND r.id = sqlc.arg(resource_id)::BIGINT
  -- shared:homework_resource_eligibility:begin
  AND r.status = 'published'
  AND (
      r.audience_type = 'school'
      OR (r.audience_type = 'sections' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
      OR (r.audience_type = 'grades' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
      OR (r.audience_type = 'individuals' AND EXISTS (
          SELECT 1 FROM learning_resource_targets t
          WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
            AND t.target_type = 'student' AND t.target_id = lr.student_id))
  )
  -- shared:homework_resource_eligibility:end
;

-- ── Summaries ──────────────────────────────────────────────────

-- The homework board's figures, in one round trip: assignments open for
-- work, those due in the coming week, work handed in and not yet graded, and
-- published resources. created_by holds an account to its own.
-- name: GetHomeworkBoardSummary :one
SELECT
    (SELECT COUNT(*)
     FROM homework_assignments a
     WHERE a.institution_id = sqlc.arg(institution_id)::INT AND a.status = 'published'
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR a.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
    )::BIGINT AS active_assignments,
    (SELECT COUNT(*)
     FROM homework_assignments a
     WHERE a.institution_id = sqlc.arg(institution_id)::INT AND a.status = 'published'
       AND a.due_at >= sqlc.arg(now_at)::TIMESTAMPTZ AND a.due_at <= sqlc.arg(week_end)::TIMESTAMPTZ
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR a.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
    )::BIGINT AS due_next_7_days,
    (SELECT COUNT(*)
     FROM homework_assignments a
     JOIN homework_submissions s ON s.institution_id = a.institution_id AND s.assignment_id = a.id
     WHERE a.institution_id = sqlc.arg(institution_id)::INT AND a.status IN ('published', 'closed')
       AND s.status IN ('submitted', 'resubmitted')
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR a.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
    )::BIGINT AS needs_grading,
    (SELECT COUNT(*)
     FROM learning_resources r
     WHERE r.institution_id = sqlc.arg(institution_id)::INT AND r.status = 'published'
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR r.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
    )::BIGINT AS published_resources,
    (SELECT COUNT(*)
     FROM homework_assignments a
     WHERE a.institution_id = sqlc.arg(institution_id)::INT AND a.status = 'draft'
       AND (sqlc.arg(all_drafts)::BOOLEAN OR a.created_by_user_id = sqlc.arg(actor_user_id)::BIGINT)
       AND (sqlc.narg(created_by_user_id)::BIGINT IS NULL OR a.created_by_user_id = sqlc.narg(created_by_user_id)::BIGINT)
    )::BIGINT AS draft_assignments;

-- A learner's figures, in one round trip (as ListMyAssignmentsCursor's
-- states and ListMyResourcesCursor): to do (pending or returned), overdue,
-- handed in and awaiting a grade, graded, and resources shared with it
-- name: GetMyHomeworkSummary :one
WITH
-- shared:homework_learner_scope:begin
learner AS MATERIALIZED (
    SELECT
        s.id AS student_id,
        array_remove(array_append(se.grade_ids, COALESCE(s.grade_id, c.grade_id)::BIGINT), NULL)::BIGINT[] AS grade_ids,
        array_remove(array_append(se.section_ids, s.section_id), NULL)::BIGINT[] AS section_ids
    FROM students s
    LEFT JOIN classes c ON c.id = s.section_id
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(array_agg(ec.grade_id::BIGINT), '{}')::BIGINT[] AS grade_ids,
            COALESCE(array_agg(ec.id), '{}')::BIGINT[] AS section_ids
        FROM class_enrolments ce
        JOIN classes ec ON ec.id = ce.class_id AND ec.institution_id = s.institution_id AND ec.status = 'active'
        WHERE ce.student_id = s.user_id
    ) se
    WHERE s.id = sqlc.arg(student_id)::BIGINT
      AND s.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
)
-- shared:homework_learner_scope:end
,
-- shared:homework_assignment_candidates:begin
assignment_candidates AS (
    SELECT t.assignment_id AS id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.assignment_id
    FROM homework_assignment_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_assignment_candidates:end
,
-- shared:homework_resource_candidates:begin
resource_candidates AS (
    SELECT r.id
    FROM learning_resources r
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      AND r.status = 'published' AND r.audience_type = 'school'
      AND EXISTS (SELECT 1 FROM learner)
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'section'
      AND t.target_id = ANY ((SELECT lr.section_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'grade'
      AND t.target_id = ANY ((SELECT lr.grade_ids FROM learner lr)::BIGINT[])
    UNION
    SELECT t.resource_id
    FROM learning_resource_targets t
    WHERE t.institution_id = sqlc.arg(institution_id)::INT AND t.target_type = 'student'
      AND t.target_id = (SELECT lr.student_id FROM learner lr)
)
-- shared:homework_resource_candidates:end
,
states AS (
    SELECT
        -- shared:homework_learner_state:begin
        (CASE
            WHEN a.submission_mode = 'no_submission' THEN 'info'
            WHEN sub.status = 'graded' THEN 'graded'
            WHEN sub.status = 'returned' THEN 'returned'
            WHEN sub.status IN ('submitted', 'resubmitted') THEN 'submitted'
            WHEN a.status = 'closed' OR a.due_at < sqlc.arg(now_at)::TIMESTAMPTZ THEN 'overdue'
            ELSE 'pending'
        END)::TEXT AS learner_state
        -- shared:homework_learner_state:end
    FROM assignment_candidates cand
    JOIN homework_assignments a ON a.id = cand.id
    CROSS JOIN learner lr
    LEFT JOIN homework_submissions sub
        ON sub.institution_id = a.institution_id AND sub.assignment_id = a.id AND sub.student_id = lr.student_id
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      -- shared:homework_assignment_eligibility:begin
      AND a.status IN ('published', 'closed')
      AND (
          (a.audience_type = 'sections' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
          OR (a.audience_type = 'grades' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
          OR (a.audience_type = 'individuals' AND EXISTS (
              SELECT 1 FROM homework_assignment_targets t
              WHERE t.institution_id = a.institution_id AND t.assignment_id = a.id
                AND t.target_type = 'student' AND t.target_id = lr.student_id))
      )
      -- shared:homework_assignment_eligibility:end
),
shared_resources AS (
    SELECT r.id
    FROM resource_candidates cand
    JOIN learning_resources r ON r.id = cand.id
    CROSS JOIN learner lr
    WHERE r.institution_id = sqlc.arg(institution_id)::INT
      -- shared:homework_resource_eligibility:begin
      AND r.status = 'published'
      AND (
          r.audience_type = 'school'
          OR (r.audience_type = 'sections' AND EXISTS (
              SELECT 1 FROM learning_resource_targets t
              WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
                AND t.target_type = 'section' AND t.target_id = ANY (lr.section_ids)))
          OR (r.audience_type = 'grades' AND EXISTS (
              SELECT 1 FROM learning_resource_targets t
              WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
                AND t.target_type = 'grade' AND t.target_id = ANY (lr.grade_ids)))
          OR (r.audience_type = 'individuals' AND EXISTS (
              SELECT 1 FROM learning_resource_targets t
              WHERE t.institution_id = r.institution_id AND t.resource_id = r.id
                AND t.target_type = 'student' AND t.target_id = lr.student_id))
      )
      -- shared:homework_resource_eligibility:end
)
SELECT
    (SELECT COUNT(*) FROM states s WHERE s.learner_state IN ('pending', 'returned'))::BIGINT AS pending_count,
    (SELECT COUNT(*) FROM states s WHERE s.learner_state = 'overdue')::BIGINT AS overdue_count,
    (SELECT COUNT(*) FROM states s WHERE s.learner_state = 'submitted')::BIGINT AS submitted_count,
    (SELECT COUNT(*) FROM states s WHERE s.learner_state = 'graded')::BIGINT AS graded_count,
    (SELECT COUNT(*) FROM shared_resources)::BIGINT AS resources_count;
