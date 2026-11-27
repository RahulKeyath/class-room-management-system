-- ============================================================
-- gradebook.sql — sqlc queries for assessments and results
-- ============================================================
-- A teacher teaches a course in a section through an active course assignment
-- or a slot on the timetable. Queries that take a nullable teacher_id apply
-- that rule when it is set and see everything when it is NULL.

-- The sections of a term with the courses that may be assessed in each: every
-- active course, or for a teacher only the courses they teach there. A
-- teacher also gets the sections they are class teacher of, whose students'
-- results they may see, with the courses they teach there, if any (a row with
-- no course when none).
-- name: ListGradebookClasses :many
SELECT
    cl.id AS section_id,
    cl.name AS class_name,
    cl.section_name,
    g.id AS grade_id,
    g.name AS grade_name,
    co.id AS course_id,
    co.name AS course_name,
    co.code AS course_code
FROM classes cl
JOIN grades g ON cl.grade_id = g.id
LEFT JOIN courses co ON co.institution_id = g.institution_id AND co.status = 'active'
    AND (
        sqlc.narg(teacher_id)::BIGINT IS NULL
        OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = cl.id AND ca.course_id = co.id AND ca.teacher_id = sqlc.narg(teacher_id)::BIGINT AND ca.status = 'active')
        OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = cl.id AND ts.course_id = co.id AND ts.teacher_id = sqlc.narg(teacher_id)::BIGINT)
    )
WHERE cl.institution_id = sqlc.arg(institution_id)::INT
  AND cl.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND cl.status = 'active'
  AND (co.id IS NOT NULL OR cl.teacher_id = sqlc.narg(teacher_id)::BIGINT)
ORDER BY g.level_order ASC, cl.section_name ASC, co.name ASC;

-- Whether a teacher teaches a course in a section, or (section_id NULL) in any
-- section of a grade in a term
-- name: TeacherTeachesCourse :one
SELECT EXISTS (
    SELECT 1 FROM classes cl
    WHERE cl.institution_id = sqlc.arg(institution_id)::INT
      AND cl.academic_term_id = sqlc.arg(academic_term_id)::INT
      AND cl.grade_id = sqlc.arg(grade_id)::INT
      AND (sqlc.narg(section_id)::BIGINT IS NULL OR cl.id = sqlc.narg(section_id)::BIGINT)
      AND (
          EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = cl.id AND ca.course_id = sqlc.arg(course_id)::INT AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT AND ca.status = 'active')
          OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = cl.id AND ts.course_id = sqlc.arg(course_id)::INT AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT)
      )
)::BOOLEAN AS teaches;

-- Whether a teacher teaches a course in every active section of a grade in a
-- term, so may manage an assessment set for the whole grade
-- name: TeacherTeachesWholeGrade :one
SELECT (
    COUNT(*) > 0
    AND COALESCE(bool_and(
        EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = cl.id AND ca.course_id = sqlc.arg(course_id)::INT AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT AND ca.status = 'active')
        OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = cl.id AND ts.course_id = sqlc.arg(course_id)::INT AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT)
    ), FALSE)
)::BOOLEAN AS teaches
FROM classes cl
WHERE cl.institution_id = sqlc.arg(institution_id)::INT
  AND cl.academic_term_id = sqlc.arg(academic_term_id)::INT
  AND cl.grade_id = sqlc.arg(grade_id)::INT
  AND cl.status = 'active';

-- How much of a student's results a teacher may see: all of them as the class
-- teacher of the student's section, else those of the courses they teach in
-- it. No row when the student has no section.
-- name: GetTeacherStudentAccess :one
SELECT
    COALESCE(cl.teacher_id = sqlc.arg(teacher_id)::BIGINT, FALSE)::BOOLEAN AS is_class_teacher,
    ARRAY(
        SELECT ca.course_id FROM course_assignments ca
        WHERE ca.section_id = cl.id AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT AND ca.status = 'active'
        UNION
        SELECT ts.course_id FROM timetable_slots ts
        WHERE ts.section_id = cl.id AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT
    )::INT[] AS course_ids
FROM students s
JOIN classes cl ON s.section_id = cl.id
WHERE s.id = sqlc.arg(student_id)::BIGINT
  AND s.institution_id = sqlc.arg(institution_id)::INT;

-- A term's assessments, newest first. A section filter keeps the section's own
-- assessments and those set for its whole grade. Each assessment's students
-- are its section's active students, or its grade's for a grade-wide one,
-- counted once per section and grade rather than once per assessment.
-- name: ListAssessments :many
WITH section_counts AS (
    SELECT s.section_id, COUNT(*) AS student_count
    FROM students s
    WHERE s.institution_id = sqlc.arg(institution_id) AND s.enrollment_status = 'active'
      AND s.section_id IS NOT NULL
    GROUP BY s.section_id
),
grade_counts AS (
    SELECT s.grade_id, COUNT(*) AS student_count
    FROM students s
    WHERE s.institution_id = sqlc.arg(institution_id) AND s.enrollment_status = 'active'
      AND s.grade_id IS NOT NULL
    GROUP BY s.grade_id
)
SELECT
    a.id, a.academic_term_id, a.grade_id, a.section_id, a.course_id,
    a.title, a.assessment_type,
    a.total_marks::FLOAT8 AS total_marks,
    a.passing_marks::FLOAT8 AS passing_marks,
    a.weight_percentage::FLOAT8 AS weight_percentage,
    a.assessment_date, a.status,
    c.name AS course_name, c.code AS course_code,
    g.name AS grade_name,
    COALESCE(cl.name, '')::TEXT AS class_name,
    COALESCE(cl.section_name, '')::VARCHAR AS section_name,
    COALESCE(CASE WHEN a.section_id IS NULL THEN gc.student_count ELSE sc.student_count END, 0)::BIGINT AS student_count,
    COUNT(ar.id)::BIGINT AS graded_count,
    COALESCE(ROUND(AVG(ar.marks_obtained * 100 / NULLIF(a.total_marks, 0)), 1), 0)::FLOAT8 AS average_percentage
FROM assessments a
JOIN courses c ON a.course_id = c.id
JOIN grades g ON a.grade_id = g.id
LEFT JOIN classes cl ON a.section_id = cl.id
LEFT JOIN section_counts sc ON sc.section_id = a.section_id
LEFT JOIN grade_counts gc ON a.section_id IS NULL AND gc.grade_id = a.grade_id
LEFT JOIN assessment_results ar ON ar.assessment_id = a.id AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
WHERE a.institution_id = sqlc.arg(institution_id)
  AND a.academic_term_id = sqlc.arg(academic_term_id)
  AND (
      sqlc.narg(section_id)::BIGINT IS NULL
      OR a.section_id = sqlc.narg(section_id)::BIGINT
      OR (a.section_id IS NULL AND a.grade_id = (SELECT x.grade_id FROM classes x WHERE x.id = sqlc.narg(section_id)::BIGINT))
  )
  AND (sqlc.narg(course_id)::INT IS NULL OR a.course_id = sqlc.narg(course_id)::INT)
  AND (
      sqlc.narg(teacher_id)::BIGINT IS NULL
      OR EXISTS (
          SELECT 1 FROM classes tc
          WHERE (tc.id = a.section_id OR (a.section_id IS NULL AND tc.grade_id = a.grade_id AND tc.academic_term_id = a.academic_term_id))
            AND (
                EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = tc.id AND ca.course_id = a.course_id AND ca.teacher_id = sqlc.narg(teacher_id)::BIGINT AND ca.status = 'active')
                OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = tc.id AND ts.course_id = a.course_id AND ts.teacher_id = sqlc.narg(teacher_id)::BIGINT)
            )
      )
  )
GROUP BY a.id, c.name, c.code, g.name, cl.name, cl.section_name, sc.student_count, gc.student_count
ORDER BY a.assessment_date DESC, a.id DESC;

-- name: GetAssessment :one
SELECT
    a.id, a.academic_term_id, a.grade_id, a.section_id, a.course_id,
    a.title, a.assessment_type,
    a.total_marks::FLOAT8 AS total_marks,
    a.passing_marks::FLOAT8 AS passing_marks,
    a.weight_percentage::FLOAT8 AS weight_percentage,
    a.assessment_date, a.status,
    c.name AS course_name, c.code AS course_code,
    g.name AS grade_name,
    COALESCE(cl.name, '')::TEXT AS class_name,
    COALESCE(cl.section_name, '')::VARCHAR AS section_name,
    t.name AS term_name
FROM assessments a
JOIN courses c ON a.course_id = c.id
JOIN grades g ON a.grade_id = g.id
JOIN academic_terms t ON a.academic_term_id = t.id
LEFT JOIN classes cl ON a.section_id = cl.id
WHERE a.id = sqlc.arg(id) AND a.institution_id = sqlc.arg(institution_id);

-- name: CreateAssessment :one
INSERT INTO assessments (
    institution_id, academic_term_id, grade_id, section_id, course_id,
    title, assessment_type, total_marks, passing_marks, weight_percentage,
    assessment_date, status, created_by_user_id
) VALUES (
    sqlc.arg(institution_id), sqlc.arg(academic_term_id), sqlc.arg(grade_id), sqlc.narg(section_id), sqlc.arg(course_id),
    sqlc.arg(title), sqlc.arg(assessment_type), sqlc.arg(total_marks)::FLOAT8, sqlc.arg(passing_marks)::FLOAT8, sqlc.arg(weight_percentage)::FLOAT8,
    sqlc.arg(assessment_date), 'published', sqlc.arg(created_by_user_id)
)
RETURNING id;

-- Its term, grade, section and course stay fixed, as its results depend on them
-- name: UpdateAssessment :exec
UPDATE assessments
SET
    title = sqlc.arg(title),
    assessment_type = sqlc.arg(assessment_type),
    total_marks = sqlc.arg(total_marks)::FLOAT8,
    passing_marks = sqlc.arg(passing_marks)::FLOAT8,
    weight_percentage = sqlc.arg(weight_percentage)::FLOAT8,
    assessment_date = sqlc.arg(assessment_date),
    updated_at = NOW()
WHERE id = sqlc.arg(id)
  AND institution_id = sqlc.arg(institution_id);

-- Completing an assessment releases its results, dated now unless they already
-- were; any other status withdraws them.
-- name: UpdateAssessmentStatus :exec
UPDATE assessments
SET
    status = sqlc.arg(status)::VARCHAR,
    results_released_at = CASE
        WHEN sqlc.arg(status)::VARCHAR <> 'completed' THEN NULL
        WHEN status = 'completed' THEN COALESCE(results_released_at, NOW())
        ELSE NOW()
    END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)
  AND institution_id = sqlc.arg(institution_id);

-- Its results go with it through ON DELETE CASCADE
-- name: DeleteAssessment :execrows
DELETE FROM assessments
WHERE id = sqlc.arg(id)
  AND institution_id = sqlc.arg(institution_id);

-- How many students have a result (marks or an absence) recorded
-- name: CountRecordedResults :one
SELECT COUNT(*) FROM assessment_results
WHERE institution_id = sqlc.arg(institution_id)
  AND assessment_id = sqlc.arg(assessment_id)
  AND (marks_obtained IS NOT NULL OR is_absent);

-- How many of the students an assessment is for (its whole roster, whoever
-- asks) have no result recorded yet, by section
-- name: CountUnrecordedResultsBySection :many
SELECT
    COALESCE(cl.name, '')::TEXT AS class_name,
    COUNT(*)::BIGINT AS missing
FROM assessments a
JOIN students s ON s.institution_id = a.institution_id
    AND s.enrollment_status = 'active'
    AND (s.section_id = a.section_id OR (a.section_id IS NULL AND s.grade_id = a.grade_id))
LEFT JOIN classes cl ON s.section_id = cl.id
WHERE a.id = sqlc.arg(assessment_id)
  AND a.institution_id = sqlc.arg(institution_id)
  AND NOT EXISTS (
      SELECT 1 FROM assessment_results ar
      WHERE ar.assessment_id = a.id AND ar.student_id = s.id
        AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
  )
GROUP BY cl.name, cl.section_name
ORDER BY cl.section_name ASC NULLS LAST;

-- The marks recorded for an assessment, to re-derive grades when its total changes
-- name: ListRecordedMarks :many
SELECT id, marks_obtained::FLOAT8 AS marks_obtained, grade
FROM assessment_results
WHERE institution_id = sqlc.arg(institution_id)
  AND assessment_id = sqlc.arg(assessment_id)
  AND marks_obtained IS NOT NULL;

-- name: SetResultGrade :exec
UPDATE assessment_results
SET grade = sqlc.arg(grade)
WHERE id = sqlc.arg(id) AND institution_id = sqlc.arg(institution_id);

-- Lookups that check a new assessment's references belong to the institution
-- name: GetGradebookTerm :one
SELECT id, name, start_date, end_date
FROM academic_terms
WHERE id = $1 AND institution_id = $2;

-- name: GetGradebookGrade :one
SELECT id, name FROM grades
WHERE id = $1 AND institution_id = $2;

-- name: GetGradebookSection :one
SELECT id, academic_term_id, grade_id, status FROM classes
WHERE id = sqlc.arg(id) AND institution_id = sqlc.arg(institution_id)::INT;

-- name: GetGradebookCourse :one
SELECT id, name, status FROM courses
WHERE id = $1 AND institution_id = $2;

-- The students an assessment is for, with their result when one is recorded.
-- A teacher (teacher_id set) only gets the sections where they teach the course.
-- name: GetAssessmentRoster :many
SELECT
    s.id AS student_id,
    s.admission_number,
    COALESCE(s.roll_number, '')::VARCHAR AS roll_number,
    u.full_name AS student_name,
    COALESCE(cl.name, '')::TEXT AS class_name,
    ar.id AS result_id,
    ar.marks_obtained,
    COALESCE(ar.is_absent, FALSE)::BOOLEAN AS is_absent,
    COALESCE(ar.is_excused, FALSE)::BOOLEAN AS is_excused,
    COALESCE(ar.grade, '')::VARCHAR AS grade,
    COALESCE(ar.remarks, '')::VARCHAR AS remarks,
    gb.full_name AS graded_by_name,
    ar.updated_at AS graded_at
FROM assessments a
JOIN students s ON s.institution_id = a.institution_id
    AND s.enrollment_status = 'active'
    AND (s.section_id = a.section_id OR (a.section_id IS NULL AND s.grade_id = a.grade_id))
JOIN users u ON s.user_id = u.id
LEFT JOIN classes cl ON s.section_id = cl.id
LEFT JOIN assessment_results ar ON ar.assessment_id = a.id AND ar.student_id = s.id
LEFT JOIN users gb ON ar.graded_by_user_id = gb.id
WHERE a.id = sqlc.arg(assessment_id)
  AND a.institution_id = sqlc.arg(institution_id)
  AND (
      sqlc.narg(teacher_id)::BIGINT IS NULL
      OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = s.section_id AND ca.course_id = a.course_id AND ca.teacher_id = sqlc.narg(teacher_id)::BIGINT AND ca.status = 'active')
      OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = s.section_id AND ts.course_id = a.course_id AND ts.teacher_id = sqlc.narg(teacher_id)::BIGINT)
  )
ORDER BY cl.section_name NULLS LAST, NULLIF(s.roll_number, '') IS NULL, LENGTH(s.roll_number), s.roll_number, u.full_name;

-- name: UpsertAssessmentResult :exec
INSERT INTO assessment_results (
    institution_id, assessment_id, student_id, marks_obtained, is_absent, is_excused, grade, remarks, graded_by_user_id, updated_at
) VALUES (
    sqlc.arg(institution_id), sqlc.arg(assessment_id), sqlc.arg(student_id), sqlc.narg(marks_obtained)::FLOAT8,
    sqlc.arg(is_absent), sqlc.arg(is_excused), sqlc.arg(grade), sqlc.arg(remarks), sqlc.arg(graded_by_user_id),
    COALESCE(sqlc.narg(updated_at)::TIMESTAMPTZ, NOW())
)
ON CONFLICT (institution_id, assessment_id, student_id)
DO UPDATE SET
    marks_obtained = EXCLUDED.marks_obtained,
    is_absent = EXCLUDED.is_absent,
    is_excused = EXCLUDED.is_excused,
    grade = EXCLUDED.grade,
    remarks = EXCLUDED.remarks,
    graded_by_user_id = EXCLUDED.graded_by_user_id,
    updated_at = COALESCE(sqlc.narg(updated_at)::TIMESTAMPTZ, NOW());

-- Clearing a result removes it, rather than leaving an empty row behind
-- name: DeleteAssessmentResult :exec
DELETE FROM assessment_results
WHERE institution_id = sqlc.arg(institution_id)
  AND assessment_id = sqlc.arg(assessment_id)
  AND student_id = sqlc.arg(student_id);

-- A marking session's results in one statement, a row per student (the
-- arrays run in parallel). An absent student's marks are ignored and stored
-- as NULL. Sessions never name a student twice.
-- name: UpsertAssessmentResults :exec
INSERT INTO assessment_results (
    institution_id, assessment_id, student_id, marks_obtained, is_absent, is_excused, grade, remarks, graded_by_user_id, updated_at
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(assessment_id)::BIGINT, r.student_id,
    CASE WHEN r.is_absent THEN NULL ELSE r.marks END,
    r.is_absent, r.is_excused, r.grade, r.remarks, sqlc.arg(graded_by_user_id)::BIGINT, NOW()
FROM (
    SELECT
        unnest(sqlc.arg(student_ids)::BIGINT[]) AS student_id,
        unnest(sqlc.arg(marks)::FLOAT8[]) AS marks,
        unnest(sqlc.arg(is_absent)::BOOLEAN[]) AS is_absent,
        unnest(sqlc.arg(is_excused)::BOOLEAN[]) AS is_excused,
        unnest(sqlc.arg(grades)::TEXT[]) AS grade,
        unnest(sqlc.arg(remarks)::TEXT[]) AS remarks
) r
ON CONFLICT (institution_id, assessment_id, student_id)
DO UPDATE SET
    marks_obtained = EXCLUDED.marks_obtained,
    is_absent = EXCLUDED.is_absent,
    is_excused = EXCLUDED.is_excused,
    grade = EXCLUDED.grade,
    remarks = EXCLUDED.remarks,
    graded_by_user_id = EXCLUDED.graded_by_user_id,
    updated_at = NOW();

-- name: DeleteAssessmentResults :exec
DELETE FROM assessment_results
WHERE institution_id = sqlc.arg(institution_id)
  AND assessment_id = sqlc.arg(assessment_id)
  AND student_id = ANY(sqlc.arg(student_ids)::BIGINT[]);

-- A student's results in assessments whose results are released (completed),
-- by course and newest first.
-- name: GetStudentReportCard :many
SELECT
    ar.id AS result_id,
    a.id AS assessment_id,
    a.title AS assessment_title,
    a.assessment_type,
    a.assessment_date,
    a.total_marks::FLOAT8 AS total_marks,
    a.passing_marks::FLOAT8 AS passing_marks,
    a.weight_percentage::FLOAT8 AS weight_percentage,
    ar.marks_obtained,
    ar.is_absent,
    ar.is_excused,
    ar.grade,
    ar.remarks,
    c.id AS course_id,
    c.name AS course_name,
    c.code AS course_code,
    c.credits::FLOAT8 AS credits,
    t.id AS term_id,
    t.name AS term_name
FROM assessment_results ar
JOIN assessments a ON ar.assessment_id = a.id
JOIN courses c ON a.course_id = c.id
JOIN academic_terms t ON a.academic_term_id = t.id
WHERE ar.student_id = sqlc.arg(student_id)
  AND ar.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND a.status = 'completed'
  AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
ORDER BY c.name ASC, a.assessment_date DESC, a.id DESC;

-- A student's assessments in a term (or every term), newest first: every one
-- with a result recorded for them, and every one they are on the roster of as
-- GetAssessmentRoster draws it (their section's, or their grade's when set for
-- the whole grade), optionally only of the courses in course_ids. Drafts are
-- never included.
--
-- A result is shown once its assessment's results are released (completed),
-- or to faculty (include_unreleased) as soon as it is recorded; until then it
-- reads as nothing recorded, so a student cannot tell whether their own paper
-- has been marked. An excused absence is excused, not absent. Without a result
-- shown, an assessment held by today is pending and a later one upcoming. A
-- result is recent only when its assessment's results were published (status =
-- 'completed') since recent_since (the last day); grading, or editing marks
-- after publication, never makes it recent.
-- name: GetStudentAssessmentFeed :many
SELECT
    a.id AS assessment_id,
    a.title AS assessment_title,
    a.assessment_type,
    a.assessment_date,
    a.total_marks::FLOAT8 AS total_marks,
    a.passing_marks::FLOAT8 AS passing_marks,
    a.weight_percentage::FLOAT8 AS weight_percentage,
    c.id AS course_id,
    c.name AS course_name,
    c.code AS course_code,
    (a.status = 'completed')::BOOLEAN AS results_released,
    vr.id AS result_id,
    vr.marks_obtained,
    ROUND(vr.marks_obtained * 100 / NULLIF(a.total_marks, 0), 1) AS percentage,
    COALESCE(vr.is_absent, FALSE)::BOOLEAN AS is_absent,
    COALESCE(vr.is_excused, FALSE)::BOOLEAN AS is_excused,
    COALESCE(vr.grade, '')::VARCHAR AS grade,
    COALESCE(vr.remarks, '')::VARCHAR AS remarks,
    vr.updated_at AS graded_at,
    gb.full_name AS graded_by_name,
    (CASE
        WHEN vr.is_excused THEN 'excused'
        WHEN vr.is_absent THEN 'absent'
        WHEN vr.marks_obtained IS NOT NULL THEN 'graded'
        WHEN a.assessment_date > sqlc.arg(today)::DATE THEN 'upcoming'
        ELSE 'pending'
    END)::TEXT AS evaluation_status,
    COALESCE(
        a.status = 'completed'
            AND vr.marks_obtained IS NOT NULL
            AND a.results_released_at IS NOT NULL
            AND a.results_released_at >= sqlc.arg(recent_since)::TIMESTAMPTZ,
        FALSE
    )::BOOLEAN AS is_recent
FROM assessments a
JOIN courses c ON a.course_id = c.id
JOIN students s ON s.id = sqlc.arg(student_id)::BIGINT AND s.institution_id = a.institution_id
LEFT JOIN assessment_results ar ON ar.assessment_id = a.id
    AND ar.student_id = s.id
    AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
-- The result again, only where it may be shown
LEFT JOIN assessment_results vr ON vr.id = ar.id
    AND (a.status = 'completed' OR sqlc.arg(include_unreleased)::BOOLEAN)
LEFT JOIN users gb ON vr.graded_by_user_id = gb.id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND (sqlc.narg(course_id)::INT IS NULL OR a.course_id = sqlc.narg(course_id)::INT)
  AND (sqlc.narg(course_ids)::INT[] IS NULL OR a.course_id = ANY(sqlc.narg(course_ids)::INT[]))
  AND a.status <> 'draft'
  AND (
      ar.id IS NOT NULL
      OR (
          s.enrollment_status = 'active'
          AND (s.section_id = a.section_id OR (a.section_id IS NULL AND s.grade_id = a.grade_id))
      )
  )
ORDER BY a.assessment_date DESC, a.id DESC;

-- A student's rank in their section by overall percentage, worked out as the
-- report card does from released results: each course's percentage weighs its
-- assessments by weight (an absence counting as zero, an excused one left out)
-- and is rounded to one place, and the overall percentage weighs the courses
-- by credits (1 when none are set). Students tied on the rounded percentage
-- share a rank, and rank_tied says so.
--
-- Only students who sat (or missed unexcused) at least half the weight of the
-- released assessments set for the section in the term are ranked: one
-- excused from most of them would otherwise be ranked on the little they took.
-- Such a student is unranked (class_rank 0) with rank_withheld set. The cohort
-- is every active student of the section. One row, always.
-- name: GetStudentClassRank :one
WITH released AS (
    SELECT COALESCE(SUM(a.weight_percentage), 0) AS weight
    FROM assessments a
    JOIN classes cl ON cl.id = sqlc.arg(section_id)::BIGINT
    WHERE a.institution_id = sqlc.arg(institution_id)::INT
      AND (a.section_id = cl.id OR (a.section_id IS NULL AND a.grade_id = cl.grade_id AND a.academic_term_id = cl.academic_term_id))
      AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
      AND a.status = 'completed'
),
taken AS (
    SELECT
        ar.student_id,
        a.course_id,
        a.weight_percentage AS w,
        COALESCE(ar.marks_obtained, 0) / NULLIF(a.total_marks, 0) AS score
    FROM assessment_results ar
    JOIN assessments a ON ar.assessment_id = a.id
    JOIN students s ON ar.student_id = s.id
    WHERE ar.institution_id = sqlc.arg(institution_id)::INT
      AND s.section_id = sqlc.arg(section_id)::BIGINT
      AND s.enrollment_status = 'active'
      AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
      AND a.status = 'completed'
      AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
      AND NOT ar.is_excused
),
per_course AS (
    SELECT student_id, course_id, ROUND(SUM(w * score) * 100 / NULLIF(SUM(w), 0), 1) AS pct
    FROM taken
    GROUP BY student_id, course_id
),
per_student AS (
    SELECT
        pc.student_id,
        ROUND(COALESCE(SUM(cr.credits * pc.pct) / NULLIF(SUM(cr.credits), 0), 0), 1) AS pct,
        (SELECT SUM(t.w) FROM taken t WHERE t.student_id = pc.student_id) AS sat
    FROM per_course pc
    JOIN courses c ON pc.course_id = c.id
    CROSS JOIN LATERAL (SELECT CASE WHEN c.credits > 0 THEN c.credits ELSE 1 END AS credits) cr
    GROUP BY pc.student_id
),
ranked AS (
    SELECT ps.student_id, ps.pct, RANK() OVER (ORDER BY ps.pct DESC) AS class_rank
    FROM per_student ps, released r
    WHERE ps.sat * 2 >= r.weight
),
me AS (
    SELECT class_rank, pct FROM ranked WHERE student_id = sqlc.arg(student_id)::BIGINT
)
SELECT
    COALESCE((SELECT class_rank FROM me), 0)::BIGINT AS class_rank,
    ((SELECT COUNT(*) FROM ranked x, me WHERE x.pct = me.pct) > 1)::BOOLEAN AS rank_tied,
    (
        NOT EXISTS (SELECT 1 FROM me)
        AND EXISTS (SELECT 1 FROM per_student ps WHERE ps.student_id = sqlc.arg(student_id)::BIGINT)
    )::BOOLEAN AS rank_withheld,
    (
        SELECT COUNT(*) FROM students cs
        WHERE cs.institution_id = sqlc.arg(institution_id)::INT
          AND cs.section_id = sqlc.arg(section_id)::BIGINT
          AND cs.enrollment_status = 'active'
    )::BIGINT AS total_cohort;

-- A student's weighted percentage in each kind of assessment, with their best
-- single result in it, from released results. An absence counts as zero and an
-- excused one is left out.
-- name: GetStudentModalityBreakdown :many
SELECT
    a.assessment_type,
    COUNT(ar.id)::BIGINT AS assessment_count,
    ROUND(COALESCE(
        SUM(a.weight_percentage * COALESCE(ar.marks_obtained, 0) / NULLIF(a.total_marks, 0)) * 100
            / NULLIF(SUM(a.weight_percentage), 0),
        0
    ), 1)::FLOAT8 AS average_score,
    ROUND(COALESCE(MAX(COALESCE(ar.marks_obtained, 0) * 100 / NULLIF(a.total_marks, 0)), 0), 1)::FLOAT8 AS highest_score
FROM assessment_results ar
JOIN assessments a ON ar.assessment_id = a.id
WHERE ar.student_id = sqlc.arg(student_id)::BIGINT
  AND ar.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND a.status = 'completed'
  AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
  AND NOT ar.is_excused
GROUP BY a.assessment_type
ORDER BY average_score DESC, a.assessment_type ASC;

-- How far a student's percentages spread across each course's assessments, as
-- their population standard deviation, from released results. An absence
-- counts as zero and an excused one is left out.
-- name: GetStudentSubjectConsistency :many
SELECT
    a.course_id,
    COUNT(ar.id)::BIGINT AS assessment_count,
    ROUND(COALESCE(STDDEV_POP(COALESCE(ar.marks_obtained, 0) * 100 / NULLIF(a.total_marks, 0)), 0), 1)::FLOAT8 AS score_volatility
FROM assessment_results ar
JOIN assessments a ON ar.assessment_id = a.id
WHERE ar.student_id = sqlc.arg(student_id)::BIGINT
  AND ar.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND a.status = 'completed'
  AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
  AND NOT ar.is_excused
GROUP BY a.course_id;

-- A student's attendance in each course they have period records for. A record
-- is matched to its course through the section's slot on that weekday, as in
-- GetStudentAttendanceHistory. Late arrivals count as attended; excused
-- absences do not.
-- name: GetStudentCourseAttendanceRate :many
SELECT
    ts.course_id,
    COUNT(ar.id)::BIGINT AS total_sessions,
    COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::BIGINT AS attended_sessions,
    ROUND(COALESCE(
        COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::NUMERIC * 100 / NULLIF(COUNT(ar.id), 0),
        0
    ), 1)::FLOAT8 AS attendance_rate
FROM attendance_records ar
JOIN timetable_slots ts ON ts.period_id = ar.period_id
    AND ts.section_id = ar.section_id
    AND ts.academic_term_id = ar.academic_term_id
    AND ts.day_of_week = EXTRACT(ISODOW FROM ar.date)::SMALLINT
WHERE ar.student_id = sqlc.arg(student_id)::BIGINT
  AND ar.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR ar.academic_term_id = sqlc.narg(academic_term_id)::INT)
GROUP BY ts.course_id;

-- A student's homeroom attendance, which stands in for a course's when the
-- course has no period records. Counted as GetStudentCourseAttendanceRate does.
-- name: GetStudentDailyAttendanceRate :one
SELECT
    COUNT(ar.id)::BIGINT AS total_days,
    COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::BIGINT AS attended_days,
    ROUND(COALESCE(
        COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::NUMERIC * 100 / NULLIF(COUNT(ar.id), 0),
        0
    ), 1)::FLOAT8 AS attendance_rate
FROM attendance_records ar
WHERE ar.student_id = sqlc.arg(student_id)::BIGINT
  AND ar.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR ar.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND ar.period_id IS NULL;

-- A student's own weighted percentage month by month in a term (or every
-- term), with their best single result of the month, from released results.
-- An absence counts as zero and an excused one is left out.
-- name: GetStudentPersonalProgression :many
WITH monthly AS (
    SELECT
        date_trunc('month', a.assessment_date)::DATE AS month,
        a.academic_term_id,
        a.weight_percentage AS w,
        COALESCE(ar.marks_obtained, 0) * 100 / NULLIF(a.total_marks, 0) AS pct
    FROM assessment_results ar
    JOIN assessments a ON ar.assessment_id = a.id
    WHERE ar.student_id = sqlc.arg(student_id)::BIGINT
      AND ar.institution_id = sqlc.arg(institution_id)::INT
      AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
      AND a.status = 'completed'
      AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
      AND NOT ar.is_excused
)
SELECT
    m.month::DATE AS month,
    t.name AS term_name,
    ROUND(COALESCE(SUM(m.w * m.pct) / NULLIF(SUM(m.w), 0), 0), 1)::FLOAT8 AS score,
    ROUND(COALESCE(MAX(m.pct), 0), 1)::FLOAT8 AS peak_score
FROM monthly m
JOIN academic_terms t ON m.academic_term_id = t.id
GROUP BY m.month, t.id, t.name
ORDER BY m.month ASC, t.id ASC;

-- ── School-wide reports ─────────────────────────────────────────────
-- Every active student's standing in each course of a term (or every term),
-- optionally of one grade, worked out from released results as the report
-- card does: the course percentage weighs its assessments by weight (an
-- absence counting as zero, an excused one left out), its pass mark is
-- weighed the same way, and its spread is the population standard deviation
-- of the percentages. Credits are 1 when none are set.
-- name: ListCohortStandings :many
SELECT
    s.id AS student_id,
    s.grade_id,
    s.section_id,
    a.course_id,
    (CASE WHEN c.credits > 0 THEN c.credits ELSE 1 END)::FLOAT8 AS credits,
    ROUND(
        SUM(a.weight_percentage * COALESCE(ar.marks_obtained, 0) / NULLIF(a.total_marks, 0)) * 100
            / NULLIF(SUM(a.weight_percentage), 0),
        1
    )::FLOAT8 AS percentage,
    ROUND(
        SUM(a.weight_percentage * a.passing_marks / NULLIF(a.total_marks, 0)) * 100
            / NULLIF(SUM(a.weight_percentage), 0),
        1
    )::FLOAT8 AS pass_mark,
    COUNT(*)::BIGINT AS result_count,
    ROUND(COALESCE(STDDEV_POP(COALESCE(ar.marks_obtained, 0) * 100 / NULLIF(a.total_marks, 0)), 0), 1)::FLOAT8 AS spread
FROM assessment_results ar
JOIN assessments a ON ar.assessment_id = a.id
JOIN students s ON ar.student_id = s.id
JOIN courses c ON a.course_id = c.id
WHERE ar.institution_id = sqlc.arg(institution_id)::INT
  AND s.enrollment_status = 'active'
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND (sqlc.narg(grade_id)::INT IS NULL OR s.grade_id = sqlc.narg(grade_id)::INT)
  AND a.status = 'completed'
  AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
  AND NOT ar.is_excused
GROUP BY s.id, s.grade_id, s.section_id, a.course_id, c.credits
ORDER BY s.id, a.course_id;

-- The institution's grades (or one) with their active students by section,
-- as they are placed now; a grade without students has one row of none, and
-- students in no section a row with no section.
-- name: ListCohortPlacements :many
SELECT
    g.id AS grade_id,
    g.name AS grade_name,
    g.level_order,
    cl.id AS section_id,
    COALESCE(cl.name, '')::TEXT AS class_name,
    COALESCE(cl.section_name, '')::VARCHAR AS section_name,
    COUNT(s.id)::BIGINT AS student_count
FROM grades g
LEFT JOIN students s ON s.grade_id = g.id AND s.institution_id = g.institution_id AND s.enrollment_status = 'active'
LEFT JOIN classes cl ON s.section_id = cl.id
WHERE g.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(grade_id)::INT IS NULL OR g.id = sqlc.narg(grade_id)::INT)
GROUP BY g.id, g.name, g.level_order, cl.id, cl.name, cl.section_name
ORDER BY g.level_order ASC, cl.section_name ASC NULLS LAST;

-- How many active students the institution (or a grade) has.
-- name: CountCohortStudents :one
SELECT COUNT(*)::BIGINT FROM students
WHERE institution_id = sqlc.arg(institution_id)::INT
  AND enrollment_status = 'active'
  AND (sqlc.narg(grade_id)::INT IS NULL OR grade_id = sqlc.narg(grade_id)::INT);

-- The courses with released assessments in a term (or every term), optionally
-- set for one grade, and how many.
-- name: ListCohortCourses :many
SELECT c.id AS course_id, c.name AS course_name, c.code AS course_code, COUNT(a.id)::BIGINT AS assessment_count
FROM assessments a
JOIN courses c ON a.course_id = c.id
WHERE a.institution_id = sqlc.arg(institution_id)::INT
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND (sqlc.narg(grade_id)::INT IS NULL OR a.grade_id = sqlc.narg(grade_id)::INT)
  AND a.status = 'completed'
GROUP BY c.id, c.name, c.code
ORDER BY c.name ASC;

-- Active students' released results in each kind of assessment: the weighted
-- percentage (an absence counting as zero, an excused one left out) and the
-- best single result, as GetStudentModalityBreakdown works it out for one.
-- name: GetCohortModalityBreakdown :many
SELECT
    a.assessment_type,
    COUNT(DISTINCT a.id)::BIGINT AS assessment_count,
    ROUND(COALESCE(
        SUM(a.weight_percentage * COALESCE(ar.marks_obtained, 0) / NULLIF(a.total_marks, 0)) * 100
            / NULLIF(SUM(a.weight_percentage), 0),
        0
    ), 1)::FLOAT8 AS average_score,
    ROUND(COALESCE(MAX(COALESCE(ar.marks_obtained, 0) * 100 / NULLIF(a.total_marks, 0)), 0), 1)::FLOAT8 AS highest_score
FROM assessment_results ar
JOIN assessments a ON ar.assessment_id = a.id
JOIN students s ON ar.student_id = s.id
WHERE ar.institution_id = sqlc.arg(institution_id)::INT
  AND s.enrollment_status = 'active'
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
  AND (sqlc.narg(grade_id)::INT IS NULL OR s.grade_id = sqlc.narg(grade_id)::INT)
  AND a.status = 'completed'
  AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
  AND NOT ar.is_excused
GROUP BY a.assessment_type
ORDER BY average_score DESC, a.assessment_type ASC;

-- Month by month, each active student's weighted percentage of their released
-- results that month (as GetStudentPersonalProgression works it out), then the
-- mean of those across students and the score the top tenth reached.
-- name: GetCohortProgression :many
WITH monthly AS (
    SELECT
        ar.student_id,
        date_trunc('month', a.assessment_date)::DATE AS month,
        SUM(a.weight_percentage * COALESCE(ar.marks_obtained, 0) / NULLIF(a.total_marks, 0)) * 100
            / NULLIF(SUM(a.weight_percentage), 0) AS score
    FROM assessment_results ar
    JOIN assessments a ON ar.assessment_id = a.id
    JOIN students s ON ar.student_id = s.id
    WHERE ar.institution_id = sqlc.arg(institution_id)::INT
      AND s.enrollment_status = 'active'
      AND (sqlc.narg(academic_term_id)::INT IS NULL OR a.academic_term_id = sqlc.narg(academic_term_id)::INT)
      AND (sqlc.narg(grade_id)::INT IS NULL OR s.grade_id = sqlc.narg(grade_id)::INT)
      AND a.status = 'completed'
      AND (ar.marks_obtained IS NOT NULL OR ar.is_absent)
      AND NOT ar.is_excused
    GROUP BY ar.student_id, date_trunc('month', a.assessment_date)
)
SELECT
    month::DATE AS month,
    ROUND(AVG(score), 1)::FLOAT8 AS average_score,
    ROUND((PERCENTILE_CONT(0.9) WITHIN GROUP (ORDER BY score))::NUMERIC, 1)::FLOAT8 AS top_decile_score,
    COUNT(*)::BIGINT AS student_count
FROM monthly
GROUP BY month
ORDER BY month ASC;

-- Sets the demo assessments of every course named in every current-term section
-- of the demo institutions that has students, as the course's teacher there, else
-- the class teacher, else the first administrator, with their results released
-- the day after each was held (every student is marked as they are set). Sections that already have
-- assessments are skipped, so the seed only ever runs once.
-- name: SeedDemoAssessments :many
INSERT INTO assessments (
    institution_id, academic_term_id, grade_id, section_id, course_id, title, assessment_type,
    total_marks, passing_marks, weight_percentage, assessment_date, status, results_released_at, created_by_user_id
)
SELECT
    i.id, c.academic_term_id, c.grade_id, c.id, co.id, tpl.title, tpl.kind,
    tpl.total, tpl.passing, tpl.weight, tpl.day, 'completed',
    LEAST((tpl.day::TIMESTAMPTZ + INTERVAL '1 day'), NOW()), m.user_id
FROM institutions i
JOIN classes c ON c.institution_id = i.id AND c.status = 'active'
JOIN academic_terms t ON c.academic_term_id = t.id AND t.is_current = TRUE
JOIN courses co ON co.institution_id = i.id AND co.status = 'active' AND co.code = ANY(sqlc.arg(course_codes)::TEXT[])
CROSS JOIN LATERAL (
    SELECT
        (sqlc.arg(titles)::TEXT[])[n] AS title,
        (sqlc.arg(kinds)::TEXT[])[n] AS kind,
        (sqlc.arg(totals)::FLOAT8[])[n] AS total,
        (sqlc.arg(passing)::FLOAT8[])[n] AS passing,
        (sqlc.arg(weights)::FLOAT8[])[n] AS weight,
        (sqlc.arg(days)::DATE[])[n] AS day
    FROM generate_series(1, cardinality(sqlc.arg(titles)::TEXT[])) AS n
) tpl
CROSS JOIN LATERAL (
    SELECT COALESCE(
        (SELECT ca.teacher_id FROM course_assignments ca WHERE ca.section_id = c.id AND ca.course_id = co.id AND ca.status = 'active' ORDER BY ca.id LIMIT 1),
        (SELECT ts.teacher_id FROM timetable_slots ts WHERE ts.section_id = c.id AND ts.course_id = co.id ORDER BY ts.id LIMIT 1),
        c.teacher_id,
        (SELECT a.id FROM users a WHERE a.institution_id = i.id AND a.role = 'admin' ORDER BY a.id LIMIT 1)
    ) AS user_id
) m
WHERE i.domain = ANY(sqlc.arg(domains)::TEXT[])
  AND tpl.day BETWEEN t.start_date AND t.end_date
  AND m.user_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM students s WHERE s.section_id = c.id AND s.enrollment_status = 'active')
  AND NOT EXISTS (SELECT 1 FROM assessments x WHERE x.section_id = c.id)
RETURNING id, institution_id, section_id, course_id, title, total_marks::FLOAT8 AS total_marks, results_released_at, created_by_user_id;
