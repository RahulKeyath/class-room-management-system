-- The partial unique index on primary guardians keeps these joins to one row per student
-- name: ListStudents :many
SELECT
    s.id, s.institution_id, s.user_id, s.admission_number, s.roll_number,
    s.grade_id, s.section_id, s.date_of_birth, s.gender, s.blood_group,
    s.emergency_contact, s.address, s.enrollment_status, s.enrolled_at, s.created_at,
    u.full_name AS student_name, u.email AS student_email,
    g.name AS grade_name, g.code AS grade_code,
    c.name AS class_name, c.section_name,
    guard.id AS guardian_id, gu.full_name AS guardian_name, gu.email AS guardian_email,
    guard.phone AS guardian_phone, guard.relationship AS guardian_relationship
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN grades g ON s.grade_id = g.id
LEFT JOIN classes c ON s.section_id = c.id
LEFT JOIN student_guardians sg ON s.id = sg.student_id AND sg.is_primary = TRUE
LEFT JOIN guardians guard ON sg.guardian_id = guard.id
LEFT JOIN users gu ON guard.user_id = gu.id
WHERE s.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(grade_id)::INT IS NULL OR s.grade_id = sqlc.narg(grade_id))
  AND (sqlc.narg(section_id)::BIGINT IS NULL OR s.section_id = sqlc.narg(section_id))
  AND (sqlc.narg(status)::TEXT IS NULL OR s.enrollment_status = sqlc.narg(status))
  AND (
    sqlc.narg(search)::TEXT IS NULL OR
    u.full_name ILIKE '%' || sqlc.narg(search) || '%' OR
    s.admission_number ILIKE '%' || sqlc.narg(search) || '%' OR
    s.roll_number ILIKE '%' || sqlc.narg(search) || '%'
  )
ORDER BY s.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountStudents :one
SELECT COUNT(*)
FROM students s
JOIN users u ON s.user_id = u.id
WHERE s.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(grade_id)::INT IS NULL OR s.grade_id = sqlc.narg(grade_id))
  AND (sqlc.narg(section_id)::BIGINT IS NULL OR s.section_id = sqlc.narg(section_id))
  AND (sqlc.narg(status)::TEXT IS NULL OR s.enrollment_status = sqlc.narg(status))
  AND (
    sqlc.narg(search)::TEXT IS NULL OR
    u.full_name ILIKE '%' || sqlc.narg(search) || '%' OR
    s.admission_number ILIKE '%' || sqlc.narg(search) || '%' OR
    s.roll_number ILIKE '%' || sqlc.narg(search) || '%'
  );

-- name: CountStudentsByStatus :many
SELECT enrollment_status, COUNT(*) AS student_count
FROM students
WHERE institution_id = $1
GROUP BY enrollment_status;

-- name: CountActiveStudentsByGrade :many
SELECT g.id AS grade_id, g.name AS grade_name, g.code AS grade_code, g.level_order, COUNT(s.id) AS student_count
FROM grades g
LEFT JOIN students s ON s.grade_id = g.id AND s.enrollment_status = 'active'
WHERE g.institution_id = $1
GROUP BY g.id, g.name, g.code, g.level_order
ORDER BY g.level_order ASC;

-- name: GetStudentByID :one
SELECT
    s.id, s.institution_id, s.user_id, s.admission_number, s.roll_number,
    s.grade_id, s.section_id, s.date_of_birth, s.gender, s.blood_group,
    s.emergency_contact, s.address, s.enrollment_status, s.enrolled_at, s.created_at,
    u.full_name AS student_name, u.email AS student_email,
    g.name AS grade_name, g.code AS grade_code,
    c.name AS class_name, c.section_name, c.room_number,
    t.full_name AS class_teacher_name, t.email AS class_teacher_email,
    term.name AS term_name
FROM students s
JOIN users u ON s.user_id = u.id
LEFT JOIN grades g ON s.grade_id = g.id
LEFT JOIN classes c ON s.section_id = c.id
LEFT JOIN users t ON c.teacher_id = t.id
LEFT JOIN academic_terms term ON c.academic_term_id = term.id
WHERE s.id = $1 AND s.institution_id = $2;

-- name: GetStudentGuardians :many
SELECT
    g.id AS guardian_id, g.user_id, g.relationship, g.phone, g.alternate_phone, g.occupation,
    u.full_name AS guardian_name, u.email AS guardian_email,
    sg.is_primary, sg.can_pickup
FROM student_guardians sg
JOIN guardians g ON sg.guardian_id = g.id
JOIN users u ON g.user_id = u.id
WHERE sg.student_id = $1
ORDER BY sg.is_primary DESC, sg.created_at ASC;

-- Locks the student so concurrent updates cannot both move its enrolment
-- name: GetStudentForUpdate :one
SELECT * FROM students
WHERE id = $1 AND institution_id = $2
FOR UPDATE;

-- Locks the section so concurrent enrolments cannot overfill it
-- name: GetSectionPlacement :one
SELECT
    c.id, c.grade_id, c.capacity, c.status, term.status AS term_status,
    (SELECT COUNT(*) FROM class_enrolments ce WHERE ce.class_id = c.id) AS enrolled_count
FROM classes c
JOIN academic_terms term ON c.academic_term_id = term.id
WHERE c.institution_id = $1 AND c.id = $2
FOR UPDATE OF c;

-- Accounts made at enrolment have no password, so they cannot sign in until one is set
-- name: CreateMemberAccount :one
INSERT INTO users (
    institution_id, role_id, email, password_hash, full_name, title, department, status, role
) VALUES (
    $1, $2, $3, '', $4, $5, '', 'active', $6
)
RETURNING id, institution_id, role_id, role, email, full_name, title, department, status, created_at;

-- name: UpdateUserFullName :exec
UPDATE users SET full_name = $2
WHERE id = $1;

-- name: CreateStudentProfile :one
INSERT INTO students (
    institution_id, user_id, admission_number, roll_number,
    grade_id, section_id, date_of_birth, gender, blood_group,
    emergency_contact, address, enrollment_status, enrolled_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: UpdateStudentProfile :one
UPDATE students
SET admission_number = $3,
    roll_number = $4,
    grade_id = $5,
    section_id = $6,
    date_of_birth = $7,
    gender = $8,
    blood_group = $9,
    emergency_contact = $10,
    address = $11,
    enrollment_status = $12,
    updated_at = NOW()
WHERE id = $1 AND institution_id = $2
RETURNING *;

-- name: GetGuardianByUserID :one
SELECT * FROM guardians
WHERE user_id = $1;

-- name: GetGuardian :one
SELECT * FROM guardians
WHERE id = $1 AND institution_id = $2;

-- name: CreateGuardianProfile :one
INSERT INTO guardians (
    institution_id, user_id, relationship, occupation, phone, alternate_phone, address
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- The unique index on the primary guardian is checked row by row, so the old primary
-- must be cleared in its own statement before the new one is linked.
-- name: ClearPrimaryGuardian :exec
UPDATE student_guardians SET is_primary = FALSE
WHERE student_id = $1 AND guardian_id <> $2 AND is_primary = TRUE;

-- name: LinkStudentGuardian :one
INSERT INTO student_guardians (
    student_id, guardian_id, is_primary, can_pickup
) VALUES (
    $1, $2, $3, $4
)
ON CONFLICT (student_id, guardian_id) DO UPDATE SET
    is_primary = EXCLUDED.is_primary,
    can_pickup = EXCLUDED.can_pickup
RETURNING *;

-- name: EnrollInClass :exec
INSERT INTO class_enrolments (class_id, student_id)
VALUES ($1, $2)
ON CONFLICT (class_id, student_id) DO NOTHING;

-- name: RemoveClassEnrolment :exec
DELETE FROM class_enrolments
WHERE class_id = $1 AND student_id = $2;

-- Demo seeding: every statement matches accounts by local part on each institution's
-- own domain and skips rows that already exist, so restarts leave real data untouched.

-- name: SeedDemoStudentProfiles :exec
INSERT INTO students (
    institution_id, user_id, admission_number, grade_id, section_id,
    date_of_birth, gender, blood_group, emergency_contact, address
)
SELECT
    i.id, u.id, sqlc.arg(admission_number)::VARCHAR, g.id, sec.id,
    sqlc.arg(date_of_birth)::DATE, sqlc.arg(gender)::VARCHAR, sqlc.arg(blood_group)::VARCHAR,
    sqlc.arg(emergency_contact)::VARCHAR, sqlc.arg(address)::TEXT
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain
    AND u.institution_id = i.id AND u.role = 'student'
LEFT JOIN grades g ON g.institution_id = i.id AND g.code = sqlc.arg(grade_code)::VARCHAR
LEFT JOIN classes sec ON sec.id = (
    SELECT c.id FROM classes c
    JOIN academic_terms t ON c.academic_term_id = t.id
    WHERE c.institution_id = i.id AND c.grade_id = g.id
      AND c.section_name = sqlc.arg(section_name)::VARCHAR AND t.is_current = TRUE
    LIMIT 1
)
ON CONFLICT DO NOTHING;

-- name: SeedDemoEnrolments :exec
INSERT INTO class_enrolments (class_id, student_id)
SELECT s.section_id, s.user_id
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain AND u.institution_id = i.id
JOIN students s ON s.user_id = u.id AND s.institution_id = i.id
WHERE s.section_id IS NOT NULL
ON CONFLICT DO NOTHING;

-- name: SeedDemoGuardianProfiles :exec
INSERT INTO guardians (institution_id, user_id, relationship, occupation, phone, address)
SELECT i.id, u.id, sqlc.arg(relationship)::VARCHAR, sqlc.arg(occupation)::VARCHAR,
    sqlc.arg(phone)::VARCHAR, sqlc.arg(address)::TEXT
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain
    AND u.institution_id = i.id AND u.role = 'parent'
ON CONFLICT DO NOTHING;

-- Only students without any guardian are linked, so an unlinked demo parent stays unlinked
-- name: SeedDemoGuardianLinks :exec
INSERT INTO student_guardians (student_id, guardian_id, is_primary, can_pickup)
SELECT s.id, g.id, TRUE, TRUE
FROM institutions i
JOIN users su ON su.email = sqlc.arg(student_local_part)::TEXT || '@' || i.domain AND su.institution_id = i.id
JOIN students s ON s.user_id = su.id AND s.institution_id = i.id
JOIN users gu ON gu.email = sqlc.arg(guardian_local_part)::TEXT || '@' || i.domain AND gu.institution_id = i.id
JOIN guardians g ON g.user_id = gu.id AND g.institution_id = i.id
WHERE NOT EXISTS (SELECT 1 FROM student_guardians x WHERE x.student_id = s.id)
ON CONFLICT DO NOTHING;
