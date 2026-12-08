-- name: ListAcademicTerms :many
SELECT id, institution_id, name, code, start_date, end_date, is_current, status, created_at
FROM academic_terms
WHERE institution_id = $1
ORDER BY start_date DESC;

-- name: GetCurrentAcademicTerm :one
SELECT id, institution_id, name, code, start_date, end_date, is_current, status, created_at
FROM academic_terms
WHERE institution_id = $1 AND is_current = TRUE
LIMIT 1;

-- name: GetAcademicTerm :one
SELECT id, institution_id, name, code, start_date, end_date, is_current, status, created_at
FROM academic_terms
WHERE institution_id = $1 AND id = $2;

-- name: CreateAcademicTerm :one
INSERT INTO academic_terms (
    institution_id, name, code, start_date, end_date, is_current, status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING id, institution_id, name, code, start_date, end_date, is_current, status, created_at;

-- The unique index on the current term is checked row by row, so the old term must
-- be cleared in its own statement before the new one is set.
-- name: ClearCurrentAcademicTerm :exec
UPDATE academic_terms SET is_current = FALSE, updated_at = NOW()
WHERE institution_id = $1 AND is_current = TRUE;

-- name: SetCurrentAcademicTerm :one
UPDATE academic_terms SET is_current = TRUE, status = 'active', updated_at = NOW()
WHERE institution_id = $1 AND id = $2
RETURNING id, institution_id, name, code, start_date, end_date, is_current, status, created_at;

-- Seeds institutions without terms: just institution_id when it is given
-- (registration, under row-level security), else every one (startup).
-- name: SeedDefaultAcademicTerm :exec
INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
SELECT i.id, sqlc.arg(name)::VARCHAR, sqlc.arg(code)::VARCHAR, sqlc.arg(start_date)::DATE, sqlc.arg(end_date)::DATE, TRUE, 'active'
FROM institutions i
WHERE (sqlc.narg(institution_id)::INT IS NULL OR i.id = sqlc.narg(institution_id)::INT)
  AND NOT EXISTS (SELECT 1 FROM academic_terms t WHERE t.institution_id = i.id)
ON CONFLICT DO NOTHING;

-- name: SeedDefaultGrades :exec
INSERT INTO grades (institution_id, name, code, level_order)
SELECT i.id, 'Grade ' || s.n, 'G' || s.n, s.n
FROM institutions i
CROSS JOIN generate_series(1, sqlc.arg(grade_count)::INT) AS s(n)
WHERE (sqlc.narg(institution_id)::INT IS NULL OR i.id = sqlc.narg(institution_id)::INT)
  AND NOT EXISTS (SELECT 1 FROM grades g WHERE g.institution_id = i.id)
ON CONFLICT DO NOTHING;

-- name: ListGrades :many
SELECT id, institution_id, name, code, level_order, curriculum, description, created_at
FROM grades
WHERE institution_id = $1
ORDER BY level_order ASC;

-- name: GetGrade :one
SELECT id, institution_id, name, code, level_order, curriculum, description, created_at
FROM grades
WHERE institution_id = $1 AND id = $2;

-- name: CreateGrade :one
INSERT INTO grades (
    institution_id, name, code, level_order, curriculum, description
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING id, institution_id, name, code, level_order, curriculum, description, created_at;

-- name: ListSectionsWithDetails :many
SELECT
    c.id, c.institution_id, c.academic_term_id, c.grade_id, c.name, c.section_name,
    c.room_number, c.capacity, c.status, c.teacher_id,
    g.name AS grade_name, g.code AS grade_code, g.level_order,
    u.full_name AS teacher_name, u.email AS teacher_email,
    (SELECT COUNT(*) FROM class_enrolments ce WHERE ce.class_id = c.id) AS enrolled_count
FROM classes c
JOIN grades g ON c.grade_id = g.id
LEFT JOIN users u ON c.teacher_id = u.id
WHERE c.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(term_id)::INT IS NULL OR c.academic_term_id = sqlc.narg(term_id))
ORDER BY g.level_order ASC, c.section_name ASC;

-- name: CreateSection :one
INSERT INTO classes (
    institution_id, academic_term_id, grade_id, name, section_name, room_number, capacity, teacher_id, status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING id, institution_id, academic_term_id, grade_id, name, section_name, room_number, capacity, teacher_id, status;

-- Teachers are the active accounts whose role grants teaching delivery:
-- taking attendance, grading or recording syllabus progress, whatever the
-- role is called
-- name: ListInstitutionTeachers :many
SELECT u.id, u.full_name, u.email, u.title
FROM users u
WHERE u.institution_id = $1 AND u.status = 'active'
  AND EXISTS (
          SELECT 1 FROM roles r JOIN role_permissions rp ON rp.role_id = r.id
          WHERE r.id = u.role_id AND r.status = 'active'
            AND rp.permission_id IN ('attendance.mark', 'academics.grades', 'syllabus.deliver'))
ORDER BY u.full_name ASC;

-- name: GetInstitutionTeacher :one
SELECT u.id, u.full_name, u.email, u.title
FROM users u
WHERE u.institution_id = $1 AND u.id = $2 AND u.status = 'active'
  AND EXISTS (
          SELECT 1 FROM roles r JOIN role_permissions rp ON rp.role_id = r.id
          WHERE r.id = u.role_id AND r.status = 'active'
            AND rp.permission_id IN ('attendance.mark', 'academics.grades', 'syllabus.deliver'));

-- name: UpdateGrade :one
UPDATE grades
SET name = $3,
    code = $4,
    level_order = $5,
    curriculum = $6,
    description = $7
WHERE institution_id = $1 AND id = $2
RETURNING id, institution_id, name, code, level_order, curriculum, description, created_at;

-- name: CountSectionsForGrade :one
SELECT COUNT(*) FROM classes
WHERE institution_id = $1 AND grade_id = $2;

-- Sections and their enrolments go with the grade through ON DELETE CASCADE
-- name: DeleteGrade :execrows
DELETE FROM grades
WHERE institution_id = $1 AND id = $2;

-- name: GetSectionGrade :one
SELECT g.id, g.name, g.code, g.level_order
FROM classes c
JOIN grades g ON c.grade_id = g.id
WHERE c.institution_id = $1 AND c.id = $2;

-- A section as it stands, locked for the change about to be made to it
-- name: GetSectionForUpdate :one
SELECT id, name, section_name, room_number, capacity, teacher_id, status
FROM classes
WHERE institution_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdateSection :one
UPDATE classes
SET section_name = $3,
    name = $4,
    room_number = $5,
    capacity = $6,
    teacher_id = $7,
    status = $8
WHERE institution_id = $1 AND id = $2
RETURNING id, institution_id, academic_term_id, grade_id, name, section_name, room_number, capacity, teacher_id, status;

-- name: CountEnrolmentsForSection :one
SELECT COUNT(*) FROM class_enrolments
WHERE class_id = $1;

-- name: DeleteSection :execrows
DELETE FROM classes
WHERE institution_id = $1 AND id = $2;
