-- ============================================================
-- attendance.sql — sqlc queries for the attendance domain
-- ============================================================
-- A section attendance is taken for, with whether the given teacher may take
-- it: as its class teacher, or by teaching it on the timetable or a course
-- assignment. Pass 0 as teacher_id when no teacher is asking.
-- name: GetAttendanceSection :one
SELECT
    c.id, c.academic_term_id, c.name AS class_name, c.section_name, c.status, c.room_number,
    g.name AS grade_name, t.name AS term_name, t.start_date AS term_start, t.end_date AS term_end,
    COALESCE(
        c.teacher_id = sqlc.arg(teacher_id)::BIGINT
        OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = c.id AND ts.teacher_id = sqlc.arg(teacher_id)::BIGINT)
        OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = c.id AND ca.teacher_id = sqlc.arg(teacher_id)::BIGINT AND ca.status = 'active'),
        FALSE
    )::BOOLEAN AS is_assigned
FROM classes c
JOIN grades g ON c.grade_id = g.id
JOIN academic_terms t ON c.academic_term_id = t.id
WHERE c.id = sqlc.arg(section_id) AND c.institution_id = sqlc.arg(institution_id);

-- name: GetAttendancePeriod :one
SELECT id, name, is_break
FROM timetable_periods
WHERE id = $1 AND institution_id = $2;

-- The students attendance may be recorded for in a section
-- name: ListActiveSectionStudentIDs :many
SELECT id FROM students
WHERE section_id = $1 AND institution_id = $2 AND enrollment_status = 'active';

-- Section roster with each student's attendance for the date and period (or homeroom)
-- name: GetSectionAttendanceRoster :many
SELECT
    s.id AS student_id,
    s.admission_number,
    COALESCE(s.roll_number, '')::VARCHAR AS roll_number,
    u.full_name AS student_name,
    u.email AS student_email,
    ar.id AS attendance_id,
    COALESCE(ar.status, '')::VARCHAR AS status,
    COALESCE(ar.remarks, '')::VARCHAR AS remarks,
    ar.marked_by_user_id,
    mb.full_name AS marked_by_name,
    ar.updated_at AS marked_at
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN attendance_records ar ON ar.student_id = s.id
    AND ar.section_id = s.section_id
    AND ar.institution_id = sqlc.arg(institution_id)
    AND ar.date = sqlc.arg(attendance_date)::DATE
    AND (
        (sqlc.narg(period_id)::INT IS NULL AND ar.period_id IS NULL) OR
        (sqlc.narg(period_id)::INT IS NOT NULL AND ar.period_id = sqlc.narg(period_id)::INT)
    )
LEFT JOIN users mb ON ar.marked_by_user_id = mb.id
WHERE s.section_id = sqlc.arg(section_id)
  AND s.institution_id = sqlc.arg(institution_id)
  AND s.enrollment_status = 'active'
ORDER BY NULLIF(s.roll_number, '') IS NULL, LENGTH(s.roll_number), s.roll_number, u.full_name;

-- A section's attendance for a day is written in one statement, a row per
-- student (student_ids, statuses and remarks are parallel arrays, which
-- unnest side by side in the select list). Batches
-- never name a student twice, which ON CONFLICT DO UPDATE requires.
-- name: UpsertDailyAttendanceRecords :execrows
INSERT INTO attendance_records (
    institution_id, academic_term_id, section_id, student_id, date, period_id, status, marked_by_user_id, remarks, updated_at
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(academic_term_id)::INT, sqlc.arg(section_id)::BIGINT, r.student_id,
    sqlc.arg(date)::DATE, NULL, r.status, sqlc.arg(marked_by_user_id)::BIGINT, r.remarks, NOW()
FROM (
    SELECT
        unnest(sqlc.arg(student_ids)::BIGINT[]) AS student_id,
        unnest(sqlc.arg(statuses)::TEXT[]) AS status,
        unnest(sqlc.arg(remarks)::TEXT[]) AS remarks
) r
ON CONFLICT (institution_id, section_id, student_id, date) WHERE period_id IS NULL
DO UPDATE SET
    status = EXCLUDED.status,
    remarks = EXCLUDED.remarks,
    marked_by_user_id = EXCLUDED.marked_by_user_id,
    updated_at = NOW();

-- name: UpsertPeriodAttendanceRecords :execrows
INSERT INTO attendance_records (
    institution_id, academic_term_id, section_id, student_id, date, period_id, status, marked_by_user_id, remarks, updated_at
)
SELECT
    sqlc.arg(institution_id)::INT, sqlc.arg(academic_term_id)::INT, sqlc.arg(section_id)::BIGINT, r.student_id,
    sqlc.arg(date)::DATE, sqlc.arg(period_id)::INT, r.status, sqlc.arg(marked_by_user_id)::BIGINT, r.remarks, NOW()
FROM (
    SELECT
        unnest(sqlc.arg(student_ids)::BIGINT[]) AS student_id,
        unnest(sqlc.arg(statuses)::TEXT[]) AS status,
        unnest(sqlc.arg(remarks)::TEXT[]) AS remarks
) r
ON CONFLICT (institution_id, section_id, student_id, date, period_id) WHERE period_id IS NOT NULL
DO UPDATE SET
    status = EXCLUDED.status,
    remarks = EXCLUDED.remarks,
    marked_by_user_id = EXCLUDED.marked_by_user_id,
    updated_at = NOW();

-- School-wide totals for a date; a student is counted once, by their current
-- section's record. With teacher_id set, only the sections they teach count.
-- name: GetDailyAttendanceMetrics :one
SELECT
    COUNT(DISTINCT s.id)::BIGINT AS total_enrolled,
    COUNT(DISTINCT CASE WHEN ar.status = 'present' THEN ar.id END)::BIGINT AS present_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'absent' THEN ar.id END)::BIGINT AS absent_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'late' THEN ar.id END)::BIGINT AS late_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'excused' THEN ar.id END)::BIGINT AS excused_count
FROM students s
LEFT JOIN attendance_records ar ON ar.student_id = s.id
    AND ar.section_id = s.section_id
    AND ar.institution_id = sqlc.arg(institution_id)
    AND ar.date = sqlc.arg(attendance_date)::DATE
    AND (
        (sqlc.narg(period_id)::INT IS NULL AND ar.period_id IS NULL) OR
        ar.period_id = sqlc.narg(period_id)::INT
    )
WHERE s.institution_id = sqlc.arg(institution_id)
  AND s.section_id IS NOT NULL
  AND s.enrollment_status = 'active'
  AND (
      sqlc.narg(teacher_id)::BIGINT IS NULL
      OR EXISTS (SELECT 1 FROM classes c WHERE c.id = s.section_id AND c.teacher_id = sqlc.narg(teacher_id)::BIGINT)
      OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = s.section_id AND ts.teacher_id = sqlc.narg(teacher_id)::BIGINT)
      OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = s.section_id AND ca.teacher_id = sqlc.narg(teacher_id)::BIGINT AND ca.status = 'active')
  );

-- Every active section of a term with its attendance for the date. A teacher
-- (teacher_id set) only sees the sections they teach.
-- name: GetSectionDailyStats :many
SELECT
    c.id AS section_id,
    c.name AS class_name,
    c.section_name,
    g.name AS grade_name,
    c.room_number,
    COALESCE(ht.full_name, '')::TEXT AS class_teacher_name,
    COUNT(DISTINCT s.id)::BIGINT AS total_students,
    COUNT(DISTINCT CASE WHEN ar.status = 'present' THEN ar.id END)::BIGINT AS present_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'absent' THEN ar.id END)::BIGINT AS absent_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'late' THEN ar.id END)::BIGINT AS late_count,
    COUNT(DISTINCT CASE WHEN ar.status = 'excused' THEN ar.id END)::BIGINT AS excused_count,
    (COUNT(DISTINCT ar.id) > 0)::BOOLEAN AS is_marked
FROM classes c
JOIN grades g ON c.grade_id = g.id
LEFT JOIN users ht ON c.teacher_id = ht.id
LEFT JOIN students s ON s.section_id = c.id AND s.enrollment_status = 'active'
LEFT JOIN attendance_records ar ON ar.section_id = c.id
    AND ar.student_id = s.id
    AND ar.date = sqlc.arg(attendance_date)::DATE
    AND (
        (sqlc.narg(period_id)::INT IS NULL AND ar.period_id IS NULL) OR
        ar.period_id = sqlc.narg(period_id)::INT
    )
WHERE c.institution_id = sqlc.arg(institution_id)
  AND c.academic_term_id = sqlc.arg(academic_term_id)
  AND c.status = 'active'
  AND (
      sqlc.narg(teacher_id)::BIGINT IS NULL
      OR c.teacher_id = sqlc.narg(teacher_id)::BIGINT
      OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.section_id = c.id AND ts.teacher_id = sqlc.narg(teacher_id)::BIGINT)
      OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.section_id = c.id AND ca.teacher_id = sqlc.narg(teacher_id)::BIGINT AND ca.status = 'active')
  )
GROUP BY c.id, c.name, c.section_name, c.room_number, ht.full_name, g.name, g.level_order
ORDER BY g.level_order ASC, c.section_name ASC;

-- A student's records, newest first. The course comes from the section's slot
-- in the record's term, which the timetable keeps unique, so rows never fan out.
-- name: GetStudentAttendanceHistory :many
SELECT
    ar.id,
    ar.date,
    ar.status,
    ar.remarks,
    ar.period_id,
    tp.name AS period_name,
    co.name AS course_name
FROM attendance_records ar
LEFT JOIN timetable_periods tp ON ar.period_id = tp.id
LEFT JOIN timetable_slots ts ON ts.period_id = ar.period_id
    AND ts.section_id = ar.section_id
    AND ts.academic_term_id = ar.academic_term_id
    AND ts.day_of_week = EXTRACT(ISODOW FROM ar.date)::SMALLINT
LEFT JOIN courses co ON ts.course_id = co.id
WHERE ar.student_id = sqlc.arg(student_id)
  AND ar.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(academic_term_id)::INT IS NULL OR ar.academic_term_id = sqlc.narg(academic_term_id)::INT)
ORDER BY ar.date DESC, tp.sort_order ASC NULLS FIRST;

-- Students attending under 90% of their marked homeroom days, once at least three
-- days are marked. Late arrivals count as attended; excused absences do not.
-- name: ListAtRiskStudents :many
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
    )::FLOAT8 AS attendance_percentage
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
ORDER BY attendance_percentage ASC, u.full_name ASC
LIMIT 50;

-- The class a teacher is teaching at a time of day, in the term covering the date.
-- A period runs from its start up to, but not including, its end.
-- name: GetTeacherCurrentSession :one
SELECT
    ts.section_id,
    cl.name AS class_name,
    cl.section_name,
    g.name AS grade_name,
    ts.period_id,
    tp.name AS period_name,
    tp.start_time,
    tp.end_time,
    co.name AS course_name,
    ts.room_number
FROM timetable_slots ts
JOIN academic_terms t ON ts.academic_term_id = t.id
JOIN timetable_periods tp ON ts.period_id = tp.id
JOIN classes cl ON ts.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
JOIN courses co ON ts.course_id = co.id
WHERE ts.institution_id = sqlc.arg(institution_id)
  AND ts.teacher_id = sqlc.arg(teacher_id)
  AND ts.day_of_week = sqlc.arg(day_of_week)
  AND t.start_date <= sqlc.arg(on_date)::DATE
  AND t.end_date >= sqlc.arg(on_date)::DATE
  AND tp.start_time <= sqlc.arg(at_time)::TIME
  AND tp.end_time > sqlc.arg(at_time)::TIME
  AND cl.status = 'active'
ORDER BY t.is_current DESC
LIMIT 1;

-- The current-term section a teacher is class teacher of
-- name: GetTeacherHomeroomSection :one
SELECT c.id AS section_id, c.name AS class_name, c.section_name, g.name AS grade_name, c.room_number
FROM classes c
JOIN grades g ON c.grade_id = g.id
JOIN academic_terms t ON c.academic_term_id = t.id AND t.is_current = TRUE
WHERE c.institution_id = $1 AND c.teacher_id = $2 AND c.status = 'active'
ORDER BY g.level_order ASC, c.section_name ASC
LIMIT 1;

-- name: GetAttendanceStudent :one
SELECT s.id, s.admission_number, u.full_name, s.section_id, COALESCE(c.name, '')::TEXT AS class_name
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN classes c ON s.section_id = c.id
WHERE s.id = $1 AND s.institution_id = $2;

-- name: GetAttendanceStudentByUser :one
SELECT s.id, s.admission_number, u.full_name, s.section_id, COALESCE(c.name, '')::TEXT AS class_name
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN classes c ON s.section_id = c.id
WHERE s.user_id = $1 AND s.institution_id = $2;

-- Marks the given days' homeroom attendance for the active students of the demo
-- institutions' sections, about 93% present, 5% absent and 2% late, as their
-- class teacher or else the institution's first administrator. Sections that
-- already have attendance are skipped, so the seed only ever runs once.
-- name: SeedDemoAttendance :execrows
INSERT INTO attendance_records (
    institution_id, academic_term_id, section_id, student_id, date, period_id, status, marked_by_user_id
)
SELECT
    s.institution_id, c.academic_term_id, c.id, s.id, d.day, NULL,
    CASE WHEN r.roll < 93 THEN 'present' WHEN r.roll < 98 THEN 'absent' ELSE 'late' END,
    m.user_id
FROM institutions i
JOIN students s ON s.institution_id = i.id AND s.enrollment_status = 'active'
JOIN classes c ON c.id = s.section_id AND c.institution_id = i.id AND c.status = 'active'
JOIN academic_terms t ON c.academic_term_id = t.id AND t.is_current = TRUE
CROSS JOIN unnest(sqlc.arg(days)::DATE[]) AS d(day)
CROSS JOIN LATERAL (SELECT ABS(hashtext(s.id::TEXT || '/' || d.day::TEXT)) % 100 AS roll) r
CROSS JOIN LATERAL (
    SELECT COALESCE(c.teacher_id, (
        SELECT a.id FROM users a WHERE a.institution_id = i.id AND a.role = 'admin' ORDER BY a.id LIMIT 1
    )) AS user_id
) m
WHERE i.domain = ANY(sqlc.arg(domains)::TEXT[])
  AND d.day BETWEEN t.start_date AND t.end_date
  AND m.user_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM attendance_records x WHERE x.section_id = c.id)
ON CONFLICT DO NOTHING;
