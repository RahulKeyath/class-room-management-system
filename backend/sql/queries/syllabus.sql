-- ============================================================
-- syllabus.sql — sqlc queries for curriculum blueprints and their delivery
-- ============================================================
-- A blueprint is the ordered chapters (syllabus_units) and topics
-- (syllabus_topics) of one course for one grade in one term. Delivery is per
-- section: a syllabus_topic_progress row says a section has covered a topic.
-- A teacher teaches a course in a section through an active course assignment
-- or a slot on the timetable, as in gradebook.sql.

-- ── Lookups ─────────────────────────────────────────────────────────

-- name: GetSyllabusTerm :one
SELECT id, name, start_date, end_date, is_current, status
FROM academic_terms
WHERE id = sqlc.arg(id)::INT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: GetCurrentSyllabusTerm :one
SELECT id, name, start_date, end_date, is_current, status
FROM academic_terms
WHERE institution_id = sqlc.arg(institution_id)::INT AND is_current = TRUE
LIMIT 1;

-- name: GetSyllabusGrade :one
SELECT id, name FROM grades
WHERE id = sqlc.arg(id)::INT AND institution_id = sqlc.arg(institution_id)::INT;

-- name: GetSyllabusCourse :one
SELECT id, name, code, status FROM courses
WHERE id = sqlc.arg(id)::INT AND institution_id = sqlc.arg(institution_id)::INT;

-- A section with its grade and term
-- name: GetSyllabusSection :one
SELECT
    cl.id, cl.name AS class_name, cl.section_name, cl.status,
    g.id AS grade_id, g.name AS grade_name,
    t.id AS academic_term_id, t.name AS term_name, t.start_date AS term_start, t.end_date AS term_end,
    t.is_current AS term_is_current, t.status AS term_status
FROM classes cl
JOIN grades g ON g.id = cl.grade_id
JOIN academic_terms t ON t.id = cl.academic_term_id
WHERE cl.id = sqlc.arg(id)::BIGINT AND cl.institution_id = sqlc.arg(institution_id)::INT;

-- A chapter with the term it belongs to
-- name: GetSyllabusUnit :one
SELECT
    u.id, u.academic_term_id, u.grade_id, u.course_id, u.title, u.description, u.sort_order,
    t.status AS term_status, t.start_date AS term_start, t.end_date AS term_end
FROM syllabus_units u
JOIN academic_terms t ON t.id = u.academic_term_id
WHERE u.id = sqlc.arg(id)::BIGINT AND u.institution_id = sqlc.arg(institution_id)::INT;

-- A topic with its chapter's scope and term
-- name: GetSyllabusTopic :one
SELECT
    tp.id, tp.unit_id, tp.title, tp.description, tp.sort_order, tp.estimated_periods, tp.target_date,
    u.academic_term_id, u.grade_id, u.course_id,
    t.status AS term_status, t.start_date AS term_start, t.end_date AS term_end
FROM syllabus_topics tp
JOIN syllabus_units u ON u.id = tp.unit_id AND u.institution_id = tp.institution_id
JOIN academic_terms t ON t.id = u.academic_term_id
WHERE tp.id = sqlc.arg(id)::BIGINT AND tp.institution_id = sqlc.arg(institution_id)::INT;

-- name: TeacherTeachesSectionCourse :one
SELECT (
    EXISTS (
        SELECT 1 FROM course_assignments ca
        WHERE ca.institution_id = sqlc.arg(institution_id)::INT AND ca.section_id = sqlc.arg(section_id)::BIGINT
          AND ca.course_id = sqlc.arg(course_id)::INT AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT
          AND ca.status = 'active')
    OR EXISTS (
        SELECT 1 FROM timetable_slots ts
        WHERE ts.institution_id = sqlc.arg(institution_id)::INT AND ts.section_id = sqlc.arg(section_id)::BIGINT
          AND ts.course_id = sqlc.arg(course_id)::INT AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT)
)::BOOLEAN AS teaches;

-- The active sections sharing a grade's blueprint in a term
-- name: CountActiveGradeSections :one
SELECT COUNT(*)::INT AS sections
FROM classes
WHERE institution_id = sqlc.arg(institution_id)::INT AND academic_term_id = sqlc.arg(academic_term_id)::INT
  AND grade_id = sqlc.arg(grade_id)::INT AND status = 'active';

-- A student's own active profile and section
-- name: GetLearnerStudentByUser :one
SELECT s.id, u.full_name, s.admission_number, s.section_id, COALESCE(cl.name, '')::TEXT AS class_name
FROM students s
JOIN users u ON u.id = s.user_id
LEFT JOIN classes cl ON cl.id = s.section_id
WHERE s.user_id = sqlc.arg(user_id)::BIGINT AND s.institution_id = sqlc.arg(institution_id)::INT
  AND s.enrollment_status = 'active';

-- A parent's children, the primary guardianship first
-- name: ListSyllabusWards :many
SELECT s.id AS student_id, u.full_name, s.admission_number, s.section_id, cl.name AS class_name, s.enrollment_status
FROM guardians gd
JOIN student_guardians sg ON sg.guardian_id = gd.id
JOIN students s ON s.id = sg.student_id
JOIN users u ON u.id = s.user_id
LEFT JOIN classes cl ON cl.id = s.section_id
WHERE gd.user_id = sqlc.arg(user_id)::BIGINT AND gd.institution_id = sqlc.arg(institution_id)::INT
  AND s.institution_id = sqlc.arg(institution_id)::INT
ORDER BY sg.is_primary DESC, u.full_name ASC, s.id ASC;

-- ── Blueprint reads ─────────────────────────────────────────────────

-- The chapters and topics of a course's blueprint in order, each topic with how
-- many sections have covered it. A chapter without topics is one row with no topic.
-- name: GetTermCourseBlueprint :many
SELECT
    u.id AS unit_id, u.title AS unit_title, u.description AS unit_description, u.sort_order AS unit_sort_order,
    tp.id AS topic_id, tp.title AS topic_title, tp.description AS topic_description,
    tp.sort_order AS topic_sort_order, tp.estimated_periods, tp.target_date,
    (SELECT COUNT(*) FROM syllabus_topic_progress p WHERE p.topic_id = tp.id AND p.is_completed)::INT AS completed_sections
FROM syllabus_units u
LEFT JOIN syllabus_topics tp ON tp.unit_id = u.id AND tp.institution_id = u.institution_id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND u.grade_id = sqlc.arg(grade_id)::INT
  AND u.course_id = sqlc.arg(course_id)::INT
ORDER BY u.sort_order, u.id, tp.sort_order, tp.id;

-- Every (grade, course) of a term that has a blueprint, with its size
-- name: ListTermCurriculumCoverage :many
SELECT
    u.grade_id, g.name AS grade_name, u.course_id, co.name AS course_name, co.code AS course_code,
    COUNT(DISTINCT u.id)::INT AS unit_count,
    COUNT(tp.id)::INT AS topic_count,
    COALESCE(SUM(tp.estimated_periods), 0)::INT AS total_periods
FROM syllabus_units u
JOIN grades g ON g.id = u.grade_id
JOIN courses co ON co.id = u.course_id
LEFT JOIN syllabus_topics tp ON tp.unit_id = u.id AND tp.institution_id = u.institution_id
WHERE u.institution_id = sqlc.arg(institution_id)::INT AND u.academic_term_id = sqlc.arg(academic_term_id)::INT
GROUP BY u.grade_id, g.name, g.level_order, u.course_id, co.name, co.code
ORDER BY g.level_order, co.name, u.course_id;

-- ── Delivery reads ──────────────────────────────────────────────────

-- How far each section of a term has got through each of its courses, in one
-- pass: a (section, course) pair is listed when someone teaches the course in
-- the section, or when its grade has a blueprint for the course. With
-- teacher_id set, only the pairs that teacher teaches. Topic and period counts
-- come from the blueprint; completed counts only count topics of that same
-- blueprint, so they can never exceed it. A section named by id is listed
-- whatever its status; otherwise only active sections are.
-- name: ListSectionCoursesProgressSummary :many
WITH sections AS (
    SELECT cl.id, cl.name, cl.section_name, cl.status, g.id AS grade_id, g.name AS grade_name, g.level_order
    FROM classes cl
    JOIN grades g ON g.id = cl.grade_id
    WHERE cl.institution_id = sqlc.arg(institution_id)::INT
      AND cl.academic_term_id = sqlc.arg(academic_term_id)::INT
      AND (sqlc.narg(grade_id)::INT IS NULL OR cl.grade_id = sqlc.narg(grade_id)::INT)
      AND (sqlc.narg(section_id)::BIGINT IS NULL OR cl.id = sqlc.narg(section_id)::BIGINT)
      AND (cl.status = 'active' OR sqlc.narg(section_id)::BIGINT IS NOT NULL)
),
teaching AS (
    SELECT ca.section_id, ca.course_id, ca.teacher_id, ca.periods_per_week, 0 AS slots
    FROM course_assignments ca
    JOIN sections s ON s.id = ca.section_id
    WHERE ca.institution_id = sqlc.arg(institution_id)::INT
      AND ca.academic_term_id = sqlc.arg(academic_term_id)::INT
      AND ca.status = 'active'
    UNION ALL
    SELECT ts.section_id, ts.course_id, ts.teacher_id, 0, 1
    FROM timetable_slots ts
    JOIN sections s ON s.id = ts.section_id
    WHERE ts.institution_id = sqlc.arg(institution_id)::INT
      AND ts.academic_term_id = sqlc.arg(academic_term_id)::INT
),
taught AS (
    SELECT
        te.section_id, te.course_id,
        array_agg(DISTINCT us.full_name ORDER BY us.full_name) AS teacher_names,
        bool_or(te.teacher_id = sqlc.narg(teacher_id)::BIGINT) AS mine,
        MAX(te.periods_per_week) AS assigned_periods,
        SUM(te.slots) AS scheduled_periods
    FROM teaching te
    JOIN users us ON us.id = te.teacher_id
    GROUP BY te.section_id, te.course_id
),
units AS (
    SELECT
        u.id, u.grade_id, u.course_id,
        COUNT(tp.id) AS topics,
        COALESCE(SUM(tp.estimated_periods), 0) AS periods
    FROM syllabus_units u
    LEFT JOIN syllabus_topics tp ON tp.unit_id = u.id AND tp.institution_id = u.institution_id
    WHERE u.institution_id = sqlc.arg(institution_id)::INT
      AND u.academic_term_id = sqlc.arg(academic_term_id)::INT
      AND u.grade_id IN (SELECT s.grade_id FROM sections s)
      AND (sqlc.narg(course_id)::INT IS NULL OR u.course_id = sqlc.narg(course_id)::INT)
    GROUP BY u.id, u.grade_id, u.course_id
),
blueprint AS (
    SELECT
        grade_id, course_id,
        COUNT(*) AS total_units,
        SUM(topics) AS total_topics,
        SUM(periods) AS total_periods
    FROM units
    GROUP BY grade_id, course_id
),
pairs AS (
    SELECT s.id AS section_id, s.grade_id, x.course_id
    FROM sections s
    JOIN taught x ON x.section_id = s.id
    WHERE sqlc.narg(teacher_id)::BIGINT IS NULL OR x.mine
    UNION
    SELECT s.id, s.grade_id, b.course_id
    FROM sections s
    JOIN blueprint b ON b.grade_id = s.grade_id
    WHERE sqlc.narg(teacher_id)::BIGINT IS NULL
),
-- Only topics of the section's own blueprint count (units is this term's, and
-- the join matches the section's grade)
unit_done AS (
    SELECT
        p.section_id, un.id AS unit_id, un.course_id, un.topics,
        COUNT(*) AS completed_topics,
        SUM(tp.estimated_periods) AS completed_periods,
        MAX(p.completed_at) AS last_completed_at
    FROM syllabus_topic_progress p
    JOIN sections s ON s.id = p.section_id
    JOIN syllabus_topics tp ON tp.id = p.topic_id
    JOIN units un ON un.id = tp.unit_id AND un.grade_id = s.grade_id
    WHERE p.institution_id = sqlc.arg(institution_id)::INT AND p.is_completed
    GROUP BY p.section_id, un.id, un.course_id, un.topics
),
done AS (
    SELECT
        section_id, course_id,
        SUM(completed_topics) AS completed_topics,
        SUM(completed_periods) AS completed_periods,
        COUNT(*) FILTER (WHERE completed_topics = topics) AS completed_units,
        MAX(last_completed_at) AS last_completed_at
    FROM unit_done
    GROUP BY section_id, course_id
)
SELECT
    s.id AS section_id, s.name AS class_name, s.section_name, s.status AS section_status,
    s.grade_id, s.grade_name,
    co.id AS course_id, co.name AS course_name, co.code AS course_code,
    COALESCE(x.teacher_names, '{}')::TEXT[] AS teacher_names,
    -- The timetable's actual weekly periods, else the assignment's planned ones
    COALESCE(NULLIF(x.scheduled_periods, 0), x.assigned_periods, 0)::INT AS periods_per_week,
    COALESCE(b.total_units, 0)::INT AS total_units,
    COALESCE(d.completed_units, 0)::INT AS completed_units,
    COALESCE(b.total_topics, 0)::INT AS total_topics,
    COALESCE(b.total_periods, 0)::INT AS total_periods,
    COALESCE(d.completed_topics, 0)::INT AS completed_topics,
    COALESCE(d.completed_periods, 0)::INT AS completed_periods,
    d.last_completed_at::TIMESTAMPTZ AS last_completed_at
FROM pairs pr
JOIN sections s ON s.id = pr.section_id
JOIN courses co ON co.id = pr.course_id
LEFT JOIN taught x ON x.section_id = pr.section_id AND x.course_id = pr.course_id
LEFT JOIN blueprint b ON b.grade_id = pr.grade_id AND b.course_id = pr.course_id
LEFT JOIN done d ON d.section_id = pr.section_id AND d.course_id = pr.course_id
WHERE sqlc.narg(course_id)::INT IS NULL OR pr.course_id = sqlc.narg(course_id)::INT
ORDER BY s.level_order, s.section_name, s.id, co.name, co.id;

-- A section's blueprint topics with its progress on each: one course, or every
-- course of its grade when course_id is NULL. A chapter without topics is one
-- row with no topic.
-- name: GetSectionCourseTopicsWithProgress :many
SELECT
    u.course_id, u.id AS unit_id, u.title AS unit_title, u.description AS unit_description,
    u.sort_order AS unit_sort_order,
    tp.id AS topic_id, tp.title AS topic_title, tp.description AS topic_description,
    tp.sort_order AS topic_sort_order, tp.estimated_periods, tp.target_date,
    COALESCE(p.is_completed, FALSE)::BOOLEAN AS is_completed,
    p.completed_at,
    COALESCE(p.remarks, '')::TEXT AS remarks,
    p.updated_at AS progress_updated_at,
    cu.full_name AS completed_by_name
FROM syllabus_units u
LEFT JOIN syllabus_topics tp ON tp.unit_id = u.id AND tp.institution_id = u.institution_id
LEFT JOIN syllabus_topic_progress p ON p.topic_id = tp.id
    AND p.section_id = sqlc.arg(section_id)::BIGINT
    AND p.institution_id = u.institution_id
LEFT JOIN users cu ON cu.id = p.completed_by_user_id
WHERE u.institution_id = sqlc.arg(institution_id)::INT
  AND u.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND u.grade_id = sqlc.arg(grade_id)::INT
  AND (sqlc.narg(course_id)::INT IS NULL OR u.course_id = sqlc.narg(course_id)::INT)
ORDER BY u.course_id, u.sort_order, u.id, tp.sort_order, tp.id;

-- ── Blueprint writes ────────────────────────────────────────────────

-- A new chapter goes last in its course
-- name: CreateSyllabusUnit :one
INSERT INTO syllabus_units (
    institution_id, academic_term_id, grade_id, course_id, title, description, sort_order, created_by_user_id
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(academic_term_id)::INT, sqlc.arg(grade_id)::INT,
    sqlc.arg(course_id)::INT, sqlc.arg(title)::VARCHAR, sqlc.arg(description)::TEXT,
    COALESCE(MAX(x.sort_order), 0) + 1, sqlc.narg(created_by_user_id)::BIGINT
FROM syllabus_units x
WHERE x.institution_id = sqlc.arg(institution_id)::INT AND x.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND x.grade_id = sqlc.arg(grade_id)::INT AND x.course_id = sqlc.arg(course_id)::INT
RETURNING id, title, description, sort_order;

-- name: UpdateSyllabusUnit :one
UPDATE syllabus_units
SET title = sqlc.arg(title)::VARCHAR, description = sqlc.arg(description)::TEXT, updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
RETURNING id, title, description, sort_order;

-- Its topics and every section's progress on them go with it
-- name: DeleteSyllabusUnit :execrows
DELETE FROM syllabus_units
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- Locks a course's chapters, so concurrent reorders apply one after the other
-- name: LockSyllabusUnitScope :many
SELECT id FROM syllabus_units
WHERE institution_id = sqlc.arg(institution_id)::INT AND academic_term_id = sqlc.arg(academic_term_id)::INT
  AND grade_id = sqlc.arg(grade_id)::INT AND course_id = sqlc.arg(course_id)::INT
ORDER BY id
FOR UPDATE;

-- Numbers a course's chapters 1, 2, 3... in the order given
-- name: ReorderSyllabusUnits :execrows
UPDATE syllabus_units u
SET sort_order = o.position, updated_at = NOW()
FROM unnest(sqlc.arg(unit_ids)::BIGINT[]) WITH ORDINALITY AS o(id, position)
WHERE u.id = o.id
  AND u.institution_id = sqlc.arg(institution_id)::INT AND u.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND u.grade_id = sqlc.arg(grade_id)::INT AND u.course_id = sqlc.arg(course_id)::INT
  AND u.sort_order IS DISTINCT FROM o.position;

-- A new topic goes last in its chapter
-- name: CreateSyllabusTopic :one
INSERT INTO syllabus_topics (
    institution_id, unit_id, title, description, sort_order, estimated_periods, target_date
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(unit_id)::BIGINT, sqlc.arg(title)::VARCHAR,
    sqlc.arg(description)::TEXT, COALESCE(MAX(x.sort_order), 0) + 1,
    sqlc.arg(estimated_periods)::INT, sqlc.narg(target_date)::DATE
FROM syllabus_topics x
WHERE x.institution_id = sqlc.arg(institution_id)::INT AND x.unit_id = sqlc.arg(unit_id)::BIGINT
RETURNING id, unit_id, title, description, sort_order, estimated_periods, target_date;

-- name: UpdateSyllabusTopic :one
UPDATE syllabus_topics
SET title = sqlc.arg(title)::VARCHAR, description = sqlc.arg(description)::TEXT,
    estimated_periods = sqlc.arg(estimated_periods)::INT, target_date = sqlc.narg(target_date)::DATE,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT
RETURNING id, unit_id, title, description, sort_order, estimated_periods, target_date;

-- Every section's progress on it goes with it
-- name: DeleteSyllabusTopic :execrows
DELETE FROM syllabus_topics
WHERE id = sqlc.arg(id)::BIGINT AND institution_id = sqlc.arg(institution_id)::INT;

-- Locks a chapter's topics, so concurrent reorders apply one after the other
-- name: LockSyllabusUnitTopics :many
SELECT id FROM syllabus_topics
WHERE institution_id = sqlc.arg(institution_id)::INT AND unit_id = sqlc.arg(unit_id)::BIGINT
ORDER BY id
FOR UPDATE;

-- Numbers a chapter's topics 1, 2, 3... in the order given
-- name: ReorderSyllabusTopics :execrows
UPDATE syllabus_topics tp
SET sort_order = o.position, updated_at = NOW()
FROM unnest(sqlc.arg(topic_ids)::BIGINT[]) WITH ORDINALITY AS o(id, position)
WHERE tp.id = o.id
  AND tp.institution_id = sqlc.arg(institution_id)::INT AND tp.unit_id = sqlc.arg(unit_id)::BIGINT
  AND tp.sort_order IS DISTINCT FROM o.position;

-- ── Copying a term's blueprints ─────────────────────────────────────

-- Serializes copies into one target term, so two at once cannot both find a
-- course empty and copy it twice
-- name: LockSyllabusCopyTarget :exec
SELECT pg_advisory_xact_lock(hashtext('syllabus_copy'), sqlc.arg(academic_term_id)::INT);

-- Copies the source term's chapters (optionally of one grade and/or course) into
-- the target term, skipping every (grade, course) the target already has
-- chapters for. Ids are drawn up front, so each copy can be paired with the
-- chapter it came from and its topics copied after it.
-- name: CopyTermUnits :many
WITH source AS (
    SELECT
        u.id AS source_unit_id,
        nextval('syllabus_units_id_seq'::regclass) AS new_unit_id,
        u.grade_id, u.course_id, u.title, u.description, u.sort_order
    FROM syllabus_units u
    WHERE u.institution_id = sqlc.arg(institution_id)::INT
      AND u.academic_term_id = sqlc.arg(source_term_id)::INT
      AND (sqlc.narg(grade_id)::INT IS NULL OR u.grade_id = sqlc.narg(grade_id)::INT)
      AND (sqlc.narg(course_id)::INT IS NULL OR u.course_id = sqlc.narg(course_id)::INT)
      AND NOT EXISTS (
          SELECT 1 FROM syllabus_units x
          WHERE x.institution_id = u.institution_id
            AND x.academic_term_id = sqlc.arg(target_term_id)::INT
            AND x.grade_id = u.grade_id AND x.course_id = u.course_id)
),
inserted AS (
    INSERT INTO syllabus_units (
        id, institution_id, academic_term_id, grade_id, course_id, title, description, sort_order, created_by_user_id
    )
    SELECT
        src.new_unit_id, sqlc.arg(institution_id)::INT, sqlc.arg(target_term_id)::INT, src.grade_id,
        src.course_id, src.title, src.description, src.sort_order, sqlc.narg(created_by_user_id)::BIGINT
    FROM source src
    RETURNING id
)
SELECT src.source_unit_id, src.new_unit_id::BIGINT AS new_unit_id
FROM source src
JOIN inserted i ON i.id = src.new_unit_id
ORDER BY src.source_unit_id;

-- Copies the topics of each source chapter into its copy. Target dates move by
-- the gap between the terms' starts and are dropped when they would fall
-- outside the target term.
-- name: CopyTermTopics :execrows
INSERT INTO syllabus_topics (
    institution_id, unit_id, title, description, sort_order, estimated_periods, target_date
)
SELECT
    tp.institution_id, m.new_unit_id, tp.title, tp.description, tp.sort_order, tp.estimated_periods,
    CASE WHEN sh.day BETWEEN sqlc.arg(target_start)::DATE AND sqlc.arg(target_end)::DATE THEN sh.day END
FROM (
    SELECT
        unnest(sqlc.arg(source_unit_ids)::BIGINT[]) AS source_unit_id,
        unnest(sqlc.arg(new_unit_ids)::BIGINT[]) AS new_unit_id
) m
JOIN syllabus_topics tp ON tp.unit_id = m.source_unit_id AND tp.institution_id = sqlc.arg(institution_id)::INT
CROSS JOIN LATERAL (SELECT tp.target_date + sqlc.arg(shift_days)::INT AS day) sh;

-- ── Delivery writes ─────────────────────────────────────────────────

-- Marks a topic covered (or not) by a section. Re-marking a covered topic keeps
-- when and by whom it was first covered; unmarking clears both. Remarks change
-- only when given. A call that changes nothing writes nothing.
-- name: UpsertTopicProgress :execrows
INSERT INTO syllabus_topic_progress (
    institution_id, section_id, topic_id, is_completed, completed_at, completed_by_user_id, remarks, updated_at
)
VALUES (
    sqlc.arg(institution_id)::INT, sqlc.arg(section_id)::BIGINT, sqlc.arg(topic_id)::BIGINT,
    sqlc.arg(is_completed)::BOOLEAN,
    CASE WHEN sqlc.arg(is_completed)::BOOLEAN THEN NOW() END,
    CASE WHEN sqlc.arg(is_completed)::BOOLEAN THEN sqlc.arg(user_id)::BIGINT END,
    COALESCE(sqlc.narg(remarks)::TEXT, ''), NOW()
)
ON CONFLICT (section_id, topic_id) DO UPDATE SET
    is_completed = EXCLUDED.is_completed,
    completed_at = CASE WHEN EXCLUDED.is_completed
        THEN COALESCE(syllabus_topic_progress.completed_at, NOW()) END,
    completed_by_user_id = CASE
        WHEN NOT EXCLUDED.is_completed THEN NULL
        WHEN syllabus_topic_progress.completed_at IS NOT NULL THEN syllabus_topic_progress.completed_by_user_id
        ELSE EXCLUDED.completed_by_user_id END,
    remarks = COALESCE(sqlc.narg(remarks)::TEXT, syllabus_topic_progress.remarks),
    updated_at = NOW()
WHERE syllabus_topic_progress.is_completed IS DISTINCT FROM EXCLUDED.is_completed
   OR (sqlc.narg(remarks)::TEXT IS NOT NULL AND syllabus_topic_progress.remarks IS DISTINCT FROM sqlc.narg(remarks)::TEXT);

-- Marks every topic of a chapter covered (or not) by a section, as
-- UpsertTopicProgress does one; topics already in that state are left alone,
-- remarks included.
-- name: UpsertUnitProgress :execrows
INSERT INTO syllabus_topic_progress (
    institution_id, section_id, topic_id, is_completed, completed_at, completed_by_user_id, remarks, updated_at
)
SELECT
    tp.institution_id, sqlc.arg(section_id)::BIGINT, tp.id, sqlc.arg(is_completed)::BOOLEAN,
    CASE WHEN sqlc.arg(is_completed)::BOOLEAN THEN NOW() END,
    CASE WHEN sqlc.arg(is_completed)::BOOLEAN THEN sqlc.arg(user_id)::BIGINT END,
    '', NOW()
FROM syllabus_topics tp
WHERE tp.institution_id = sqlc.arg(institution_id)::INT AND tp.unit_id = sqlc.arg(unit_id)::BIGINT
ON CONFLICT (section_id, topic_id) DO UPDATE SET
    is_completed = EXCLUDED.is_completed,
    completed_at = CASE WHEN EXCLUDED.is_completed
        THEN COALESCE(syllabus_topic_progress.completed_at, NOW()) END,
    completed_by_user_id = CASE
        WHEN NOT EXCLUDED.is_completed THEN NULL
        WHEN syllabus_topic_progress.completed_at IS NOT NULL THEN syllabus_topic_progress.completed_by_user_id
        ELSE EXCLUDED.completed_by_user_id END,
    updated_at = NOW()
WHERE syllabus_topic_progress.is_completed IS DISTINCT FROM EXCLUDED.is_completed;

-- ── Demo seeding ────────────────────────────────────────────────────

-- The current-term (grade, course) pairs of the demo institutions that have an
-- active section but no blueprint yet. A blueprint, once there, is never
-- seeded again, so edits to it survive restarts.
-- name: ListDemoSyllabusTargets :many
SELECT
    i.id AS institution_id, t.id AS academic_term_id, t.start_date, t.end_date,
    g.id AS grade_id, g.level_order, co.id AS course_id, co.code AS course_code,
    COALESCE(adm.id, 0)::BIGINT AS admin_id -- 0: none
FROM institutions i
JOIN academic_terms t ON t.institution_id = i.id AND t.is_current = TRUE
JOIN grades g ON g.institution_id = i.id
JOIN courses co ON co.institution_id = i.id AND co.status = 'active' AND co.code = ANY(sqlc.arg(course_codes)::TEXT[])
LEFT JOIN LATERAL (
    SELECT a.id FROM users a WHERE a.institution_id = i.id AND a.role = 'admin' ORDER BY a.id LIMIT 1
) adm ON TRUE
WHERE i.domain = ANY(sqlc.arg(domains)::TEXT[])
  AND EXISTS (
      SELECT 1 FROM classes c
      WHERE c.institution_id = i.id AND c.academic_term_id = t.id AND c.grade_id = g.id AND c.status = 'active')
  AND NOT EXISTS (
      SELECT 1 FROM syllabus_units u
      WHERE u.institution_id = i.id AND u.academic_term_id = t.id AND u.grade_id = g.id AND u.course_id = co.id)
ORDER BY i.id, g.level_order, co.code;

-- name: SeedSyllabusTopics :many
INSERT INTO syllabus_topics (institution_id, unit_id, title, description, sort_order, estimated_periods, target_date)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(unit_id)::BIGINT, x.title, x.description, x.sort_order, x.periods, x.target_date
FROM (
    SELECT
        unnest(sqlc.arg(titles)::TEXT[]) AS title,
        unnest(sqlc.arg(descriptions)::TEXT[]) AS description,
        unnest(sqlc.arg(sort_orders)::INT[]) AS sort_order,
        unnest(sqlc.arg(periods)::INT[]) AS periods,
        unnest(sqlc.arg(target_dates)::DATE[]) AS target_date
) x
RETURNING id, sort_order;

-- The active sections of a grade, with who teaches a course in each: its
-- assigned teacher, a timetabled one, or the class teacher (0 when none)
-- name: ListDemoSyllabusSections :many
SELECT cl.id AS section_id, COALESCE(ca.teacher_id, ts.teacher_id, cl.teacher_id, 0)::BIGINT AS teacher_id
FROM classes cl
LEFT JOIN LATERAL (
    SELECT x.teacher_id FROM course_assignments x
    WHERE x.section_id = cl.id AND x.course_id = sqlc.arg(course_id)::INT AND x.status = 'active'
    ORDER BY x.id LIMIT 1
) ca ON TRUE
LEFT JOIN LATERAL (
    SELECT y.teacher_id FROM timetable_slots y
    WHERE y.section_id = cl.id AND y.course_id = sqlc.arg(course_id)::INT
    ORDER BY y.id LIMIT 1
) ts ON TRUE
WHERE cl.institution_id = sqlc.arg(institution_id)::INT AND cl.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND cl.grade_id = sqlc.arg(grade_id)::INT AND cl.status = 'active'
ORDER BY cl.id;

-- name: SeedSyllabusProgress :execrows
INSERT INTO syllabus_topic_progress (
    institution_id, section_id, topic_id, is_completed, completed_at, completed_by_user_id, remarks, updated_at
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(section_id)::BIGINT, x.topic_id, TRUE, x.completed_at,
    sqlc.narg(completed_by_user_id)::BIGINT, x.remarks, x.completed_at
FROM (
    SELECT
        unnest(sqlc.arg(topic_ids)::BIGINT[]) AS topic_id,
        unnest(sqlc.arg(completed_at)::TIMESTAMPTZ[]) AS completed_at,
        unnest(sqlc.arg(remarks)::TEXT[]) AS remarks
) x
ON CONFLICT (section_id, topic_id) DO NOTHING;
