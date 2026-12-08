-- name: ListTimetablePeriods :many
SELECT id, institution_id, name, period_number, start_time, end_time, is_break, sort_order
FROM timetable_periods
WHERE institution_id = $1
ORDER BY sort_order ASC, period_number ASC;

-- Shares the row lock so a period cannot become a break while a class is booked into it
-- name: GetTimetablePeriod :one
SELECT id, institution_id, name, period_number, start_time, end_time, is_break, sort_order
FROM timetable_periods
WHERE institution_id = $1 AND id = $2
FOR SHARE;

-- Locks the period so no class is booked into it while it is edited or deleted;
-- bookings take a key share lock on it through their foreign key
-- name: GetTimetablePeriodForUpdate :one
SELECT id, institution_id, name, period_number, start_time, end_time, is_break, sort_order
FROM timetable_periods
WHERE id = $1 AND institution_id = $2
FOR UPDATE;

-- Serialises bell schedule changes within one institution, so two concurrent
-- writes cannot both pass the overlap check
-- name: LockInstitutionPeriods :exec
SELECT pg_advisory_xact_lock(hashtext('timetable_periods'), sqlc.arg(institution_id)::INT);

-- Periods that share any time with the given range; touching ends do not overlap
-- name: CountOverlappingPeriods :one
SELECT COUNT(*)
FROM timetable_periods
WHERE institution_id = sqlc.arg(institution_id)
  AND start_time < sqlc.arg(end_time)::TIME
  AND end_time > sqlc.arg(start_time)::TIME;

-- Same as CountOverlappingPeriods, leaving out the period being edited
-- name: CountOverlappingPeriodsExcluding :one
SELECT COUNT(*)
FROM timetable_periods
WHERE institution_id = sqlc.arg(institution_id)
  AND id != sqlc.arg(exclude_id)
  AND start_time < sqlc.arg(end_time)::TIME
  AND end_time > sqlc.arg(start_time)::TIME;

-- name: UpdateTimetablePeriod :one
UPDATE timetable_periods
SET name = $3,
    period_number = $4,
    start_time = $5,
    end_time = $6,
    is_break = $7,
    sort_order = $8
WHERE id = $1 AND institution_id = $2
RETURNING *;

-- Slots of every term, since a period is shared by all of them
-- name: CountSlotsByPeriodID :one
SELECT COUNT(*)
FROM timetable_slots
WHERE period_id = $1 AND institution_id = $2;

-- name: CountSlotsPerPeriod :many
SELECT period_id, COUNT(*) AS slot_count
FROM timetable_slots
WHERE institution_id = $1
GROUP BY period_id;

-- The period's slots go with it through ON DELETE CASCADE
-- name: DeleteTimetablePeriod :execrows
DELETE FROM timetable_periods
WHERE id = $1 AND institution_id = $2;

-- Periods never overlap, so ordering by start time is unambiguous; only rows
-- out of place are written
-- name: ResequenceTimetablePeriods :exec
UPDATE timetable_periods p
SET sort_order = r.position
FROM (
    SELECT tp.id, ROW_NUMBER() OVER (ORDER BY tp.start_time)::INT AS position
    FROM timetable_periods tp
    WHERE tp.institution_id = sqlc.arg(institution_id)
) r
WHERE p.id = r.id AND p.institution_id = sqlc.arg(institution_id) AND p.sort_order <> r.position;

-- The term whose dates cover the day; the current term wins when terms overlap
-- name: GetAcademicTermForDate :one
SELECT id, name, is_current
FROM academic_terms
WHERE institution_id = sqlc.arg(institution_id)
  AND start_date <= sqlc.arg(on_date)::DATE
  AND end_date >= sqlc.arg(on_date)::DATE
ORDER BY is_current DESC, start_date DESC
LIMIT 1;

-- name: CreateTimetablePeriod :one
INSERT INTO timetable_periods (
    institution_id, name, period_number, start_time, end_time, is_break, sort_order
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: ListTimetableBySection :many
SELECT
    ts.id, ts.institution_id, ts.academic_term_id, ts.section_id, ts.day_of_week,
    ts.period_id, ts.course_id, ts.teacher_id, ts.room_number,
    tp.name AS period_name, tp.period_number, tp.start_time, tp.end_time, tp.is_break,
    c.name AS course_name, c.code AS course_code,
    u.full_name AS teacher_name, u.email AS teacher_email,
    cl.name AS class_name, cl.section_name,
    g.name AS grade_name, g.code AS grade_code
FROM timetable_slots ts
JOIN timetable_periods tp ON ts.period_id = tp.id
JOIN courses c ON ts.course_id = c.id
JOIN users u ON ts.teacher_id = u.id
JOIN classes cl ON ts.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
WHERE ts.institution_id = $1
  AND ts.academic_term_id = $2
  AND ts.section_id = $3
ORDER BY ts.day_of_week ASC, tp.sort_order ASC;

-- Same columns as ListTimetableBySection so the rows convert into one another
-- name: ListTimetableByTeacher :many
SELECT
    ts.id, ts.institution_id, ts.academic_term_id, ts.section_id, ts.day_of_week,
    ts.period_id, ts.course_id, ts.teacher_id, ts.room_number,
    tp.name AS period_name, tp.period_number, tp.start_time, tp.end_time, tp.is_break,
    c.name AS course_name, c.code AS course_code,
    u.full_name AS teacher_name, u.email AS teacher_email,
    cl.name AS class_name, cl.section_name,
    g.name AS grade_name, g.code AS grade_code
FROM timetable_slots ts
JOIN timetable_periods tp ON ts.period_id = tp.id
JOIN courses c ON ts.course_id = c.id
JOIN users u ON ts.teacher_id = u.id
JOIN classes cl ON ts.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
WHERE ts.institution_id = $1
  AND ts.academic_term_id = $2
  AND ts.teacher_id = $3
ORDER BY ts.day_of_week ASC, tp.sort_order ASC;

-- One day of ListTimetableBySection, with the same columns
-- name: ListTimetableBySectionDay :many
SELECT
    ts.id, ts.institution_id, ts.academic_term_id, ts.section_id, ts.day_of_week,
    ts.period_id, ts.course_id, ts.teacher_id, ts.room_number,
    tp.name AS period_name, tp.period_number, tp.start_time, tp.end_time, tp.is_break,
    c.name AS course_name, c.code AS course_code,
    u.full_name AS teacher_name, u.email AS teacher_email,
    cl.name AS class_name, cl.section_name,
    g.name AS grade_name, g.code AS grade_code
FROM timetable_slots ts
JOIN timetable_periods tp ON ts.period_id = tp.id
JOIN courses c ON ts.course_id = c.id
JOIN users u ON ts.teacher_id = u.id
JOIN classes cl ON ts.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
WHERE ts.institution_id = $1
  AND ts.academic_term_id = $2
  AND ts.section_id = $3
  AND ts.day_of_week = $4
ORDER BY tp.sort_order ASC;

-- One day of ListTimetableByTeacher, with the same columns
-- name: ListTimetableByTeacherDay :many
SELECT
    ts.id, ts.institution_id, ts.academic_term_id, ts.section_id, ts.day_of_week,
    ts.period_id, ts.course_id, ts.teacher_id, ts.room_number,
    tp.name AS period_name, tp.period_number, tp.start_time, tp.end_time, tp.is_break,
    c.name AS course_name, c.code AS course_code,
    u.full_name AS teacher_name, u.email AS teacher_email,
    cl.name AS class_name, cl.section_name,
    g.name AS grade_name, g.code AS grade_code
FROM timetable_slots ts
JOIN timetable_periods tp ON ts.period_id = tp.id
JOIN courses c ON ts.course_id = c.id
JOIN users u ON ts.teacher_id = u.id
JOIN classes cl ON ts.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
WHERE ts.institution_id = $1
  AND ts.academic_term_id = $2
  AND ts.teacher_id = $3
  AND ts.day_of_week = $4
ORDER BY tp.sort_order ASC;

-- name: GetTimetableSlot :one
SELECT * FROM timetable_slots
WHERE id = $1 AND institution_id = $2;

-- name: CreateTimetableSlot :one
INSERT INTO timetable_slots (
    institution_id, academic_term_id, section_id, day_of_week,
    period_id, course_id, teacher_id, room_number
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: UpdateTimetableSlot :one
UPDATE timetable_slots
SET academic_term_id = $3,
    section_id = $4,
    day_of_week = $5,
    period_id = $6,
    course_id = $7,
    teacher_id = $8,
    room_number = $9,
    updated_at = NOW()
WHERE id = $1 AND institution_id = $2
RETURNING *;

-- Returns what was removed, for the audit trail
-- name: DeleteTimetableSlot :one
DELETE FROM timetable_slots
WHERE id = $1 AND institution_id = $2
RETURNING *;

-- Slots that would double-book the section, teacher or room; the slot being
-- edited is excluded so it never conflicts with itself
-- name: ListTimetableConflicts :many
SELECT
    ts.id, ts.section_id, ts.teacher_id, ts.room_number,
    c.name AS course_name, cl.name AS class_name, u.full_name AS teacher_name
FROM timetable_slots ts
JOIN courses c ON ts.course_id = c.id
JOIN classes cl ON ts.section_id = cl.id
JOIN users u ON ts.teacher_id = u.id
WHERE ts.academic_term_id = sqlc.arg(academic_term_id)
  AND ts.day_of_week = sqlc.arg(day_of_week)
  AND ts.period_id = sqlc.arg(period_id)
  AND ts.id IS DISTINCT FROM sqlc.narg(exclude_id)::BIGINT
  AND (
      ts.section_id = sqlc.arg(section_id)
      OR ts.teacher_id = sqlc.arg(teacher_id)
      OR (sqlc.arg(room_number)::TEXT <> '' AND ts.room_number = sqlc.arg(room_number)::TEXT)
  )
ORDER BY ts.id;

-- name: GetTimetableSection :one
SELECT
    c.id, c.academic_term_id, c.name, c.section_name, c.room_number, c.status,
    g.name AS grade_name, g.code AS grade_code,
    t.name AS term_name, t.status AS term_status, t.is_current AS term_is_current
FROM classes c
JOIN grades g ON c.grade_id = g.id
JOIN academic_terms t ON c.academic_term_id = t.id
WHERE c.institution_id = $1 AND c.id = $2;

-- Unlike GetInstitutionTeacher, former teachers (any account with slots) are
-- kept so their past schedules stay viewable
-- name: GetTimetableTeacher :one
SELECT u.id, u.full_name, u.email, u.title
FROM users u
WHERE u.institution_id = $1 AND u.id = $2
  AND (EXISTS (
          SELECT 1 FROM roles r JOIN role_permissions rp ON rp.role_id = r.id
          WHERE r.id = u.role_id AND r.status = 'active'
            AND rp.permission_id IN ('attendance.mark', 'academics.grades', 'syllabus.deliver'))
       OR EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.teacher_id = u.id AND ts.institution_id = $1));

-- Whether the account teaches anything: timetable slots, subject assignments
-- or a homeroom
-- name: UserHasTeachingAssignments :one
SELECT (
    EXISTS (SELECT 1 FROM timetable_slots ts WHERE ts.teacher_id = sqlc.arg(user_id)::BIGINT AND ts.institution_id = sqlc.arg(institution_id)::INT)
    OR EXISTS (SELECT 1 FROM course_assignments ca WHERE ca.teacher_id = sqlc.arg(user_id)::BIGINT AND ca.institution_id = sqlc.arg(institution_id)::INT AND ca.status = 'active')
    OR EXISTS (SELECT 1 FROM classes c WHERE c.teacher_id = sqlc.arg(user_id)::BIGINT AND c.institution_id = sqlc.arg(institution_id)::INT)
)::BOOLEAN AS teaches;

-- name: GetStudentSectionByUser :one
SELECT id, section_id
FROM students
WHERE user_id = $1 AND institution_id = $2;

-- name: ListGuardianWards :many
SELECT s.id AS student_id, u.full_name, s.section_id, cl.name AS class_name
FROM guardians gd
JOIN student_guardians sg ON sg.guardian_id = gd.id
JOIN students s ON sg.student_id = s.id
JOIN users u ON s.user_id = u.id
LEFT JOIN classes cl ON s.section_id = cl.id
WHERE gd.user_id = $1 AND gd.institution_id = $2 AND s.institution_id = $2
ORDER BY sg.is_primary DESC, u.full_name ASC, s.id ASC;

-- name: ListInstitutionsWithoutPeriods :many
SELECT i.id FROM institutions i
WHERE NOT EXISTS (SELECT 1 FROM timetable_periods p WHERE p.institution_id = i.id)
ORDER BY i.id;

-- Current-term sections the demo timetable goes into; only sections without any
-- slot are returned, so a cleared demo timetable stays cleared
-- name: ListDemoTimetableSections :many
SELECT i.id AS institution_id, sec.academic_term_id, sec.id AS section_id, u.id AS teacher_id
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain
    AND u.institution_id = i.id AND u.role = 'teacher'
JOIN grades g ON g.institution_id = i.id AND g.code = sqlc.arg(grade_code)::VARCHAR
JOIN classes sec ON sec.institution_id = i.id AND sec.grade_id = g.id
    AND sec.section_name = sqlc.arg(section_name)::VARCHAR
JOIN academic_terms t ON sec.academic_term_id = t.id AND t.is_current = TRUE
WHERE NOT EXISTS (SELECT 1 FROM timetable_slots x WHERE x.section_id = sec.id);

-- Skipped when the period or course is missing or the slot would double-book
-- name: SeedDemoTimetableSlot :exec
INSERT INTO timetable_slots (
    institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number
)
SELECT sqlc.arg(institution_id)::INT, sqlc.arg(academic_term_id)::INT, sqlc.arg(section_id)::BIGINT,
    sqlc.arg(day_of_week)::SMALLINT, p.id, c.id, sqlc.arg(teacher_id)::BIGINT, sqlc.arg(room_number)::VARCHAR
FROM timetable_periods p
JOIN courses c ON c.institution_id = p.institution_id AND c.code = sqlc.arg(course_code)::VARCHAR
WHERE p.institution_id = sqlc.arg(institution_id)::INT
  AND p.period_number = sqlc.arg(period_number)::INT AND p.is_break = FALSE
ON CONFLICT DO NOTHING;
