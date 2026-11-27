-- The lowest-attending five of a term's at-risk students (attending under 90%
-- of at least three marked days, as ListAtRiskStudents finds them), each row
-- carrying how many students are at risk in all.
-- name: ListDashboardAtRisk :many
SELECT
    s.id AS student_id,
    s.admission_number,
    COALESCE(s.roll_number, '')::VARCHAR AS roll_number,
    u.full_name AS student_name,
    COALESCE(c.name, '')::TEXT AS class_name,
    COALESCE(c.section_name, '')::VARCHAR AS section_name,
    COUNT(ar.id)::BIGINT AS total_days,
    COUNT(CASE WHEN ar.status = 'absent' THEN 1 END)::BIGINT AS absent_days,
    COUNT(CASE WHEN ar.status = 'late' THEN 1 END)::BIGINT AS late_days,
    COUNT(CASE WHEN ar.status = 'excused' THEN 1 END)::BIGINT AS excused_days,
    ROUND(
        COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::NUMERIC * 100 / COUNT(ar.id), 1
    )::FLOAT8 AS attendance_percentage,
    (COUNT(*) OVER ())::BIGINT AS total_at_risk
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN classes c ON s.section_id = c.id
JOIN attendance_records ar ON ar.student_id = s.id AND ar.period_id IS NULL
    AND ar.institution_id = sqlc.arg(institution_id)
    AND ar.academic_term_id = sqlc.arg(academic_term_id)
WHERE s.institution_id = sqlc.arg(institution_id)
  AND s.enrollment_status = 'active'
GROUP BY s.id, s.admission_number, s.roll_number, u.full_name, c.name, c.section_name
HAVING COUNT(ar.id) >= 3
   AND COUNT(CASE WHEN ar.status IN ('present', 'late') THEN 1 END)::NUMERIC / COUNT(ar.id) < 0.90
ORDER BY attendance_percentage ASC, u.full_name ASC, s.id ASC
LIMIT 5;

-- A teacher's assessments in a term (those of the courses they teach, as
-- ListAssessments filters them), counted the same way, but only the rows a
-- dashboard shows: the first five of the grading queue (work still to grade or
-- publish first, then completed, newest first within each) and the latest
-- eight with results. Every row carries the tallies of all of them.
-- name: ListDashboardTeacherAssessments :many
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
),
taught AS (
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
      AND EXISTS (
          SELECT 1 FROM classes tc
          WHERE (tc.id = a.section_id OR (a.section_id IS NULL AND tc.grade_id = a.grade_id AND tc.academic_term_id = a.academic_term_id))
            AND (
                EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = tc.id AND ca.course_id = a.course_id AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT AND ca.status = 'active')
                OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = tc.id AND ts.course_id = a.course_id AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT)
            )
      )
    GROUP BY a.id, c.name, c.code, g.name, cl.name, cl.section_name, sc.student_count, gc.student_count
),
ranked AS (
    SELECT
        t.id, t.academic_term_id, t.grade_id, t.section_id, t.course_id,
        t.title, t.assessment_type, t.total_marks, t.passing_marks, t.weight_percentage,
        t.assessment_date, t.status, t.course_name, t.course_code, t.grade_name,
        t.class_name, t.section_name, t.student_count, t.graded_count, t.average_percentage,
        ROW_NUMBER() OVER (ORDER BY t.status = 'completed', t.assessment_date DESC, t.id DESC) AS queue_rank,
        ROW_NUMBER() OVER (PARTITION BY t.graded_count > 0 ORDER BY t.assessment_date DESC, t.id DESC) AS graded_rank,
        COUNT(*) OVER () AS total_assessments,
        COUNT(*) FILTER (WHERE t.status = 'draft') OVER () AS draft_assessments,
        COUNT(*) FILTER (WHERE t.status = 'published') OVER () AS published_assessments,
        COUNT(*) FILTER (WHERE t.status = 'completed') OVER () AS completed_assessments,
        COUNT(*) FILTER (WHERE t.graded_count > 0) OVER () AS graded_assessments,
        AVG(t.average_percentage) FILTER (WHERE t.graded_count > 0) OVER () AS graded_mean
    FROM taught t
)
SELECT
    r.id, r.academic_term_id, r.grade_id, r.section_id, r.course_id,
    r.title, r.assessment_type, r.total_marks, r.passing_marks, r.weight_percentage,
    r.assessment_date, r.status, r.course_name, r.course_code, r.grade_name,
    r.class_name, r.section_name, r.student_count, r.graded_count, r.average_percentage,
    r.queue_rank::BIGINT AS queue_rank,
    (r.queue_rank <= 5)::BOOLEAN AS in_queue,
    (r.graded_count > 0 AND r.graded_rank <= 8)::BOOLEAN AS in_chart,
    r.total_assessments::BIGINT AS total_assessments,
    r.draft_assessments::BIGINT AS draft_assessments,
    r.published_assessments::BIGINT AS published_assessments,
    r.completed_assessments::BIGINT AS completed_assessments,
    r.graded_assessments::BIGINT AS graded_assessments,
    COALESCE(r.graded_mean, 0)::FLOAT8 AS graded_mean
FROM ranked r
WHERE r.queue_rank <= 5 OR (r.graded_count > 0 AND r.graded_rank <= 8)
ORDER BY r.assessment_date DESC, r.id DESC;
