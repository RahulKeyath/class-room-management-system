-- Workload counts only the current term, which is what the directory reports on
-- name: ListStaffProfiles :many
SELECT
    sp.id, sp.institution_id, sp.user_id, sp.employee_id, sp.designation,
    sp.qualification, sp.specialization, sp.department_id, sp.joining_date,
    sp.employment_type, sp.phone, sp.emergency_contact, sp.address, sp.status, sp.created_at,
    u.full_name, u.email, u.role,
    d.name AS department_name,
    ARRAY(
        SELECT g.code || '-' || c.section_name
        FROM classes c
        JOIN grades g ON c.grade_id = g.id
        JOIN academic_terms t ON c.academic_term_id = t.id
        WHERE c.teacher_id = sp.user_id AND c.status = 'active' AND t.is_current = TRUE
        ORDER BY g.level_order, c.section_name
    )::TEXT[] AS homeroom_sections,
    (
        SELECT COUNT(*) FROM course_assignments ca
        JOIN academic_terms t ON ca.academic_term_id = t.id
        WHERE ca.teacher_id = sp.user_id AND ca.status = 'active' AND t.is_current = TRUE
    ) AS assigned_courses_count,
    (
        SELECT COALESCE(SUM(ca.periods_per_week), 0) FROM course_assignments ca
        JOIN academic_terms t ON ca.academic_term_id = t.id
        WHERE ca.teacher_id = sp.user_id AND ca.status = 'active' AND t.is_current = TRUE
    )::INT AS weekly_periods
FROM staff_profiles sp
JOIN users u ON sp.user_id = u.id
LEFT JOIN departments d ON sp.department_id = d.id
WHERE sp.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id))
  AND (sqlc.narg(status)::TEXT IS NULL OR sp.status = sqlc.narg(status))
  AND (sqlc.narg(employment_type)::TEXT IS NULL OR sp.employment_type = sqlc.narg(employment_type))
  AND (
    sqlc.narg(search)::TEXT IS NULL OR
    u.full_name ILIKE '%' || sqlc.narg(search) || '%' OR
    sp.employee_id ILIKE '%' || sqlc.narg(search) || '%' OR
    sp.designation ILIKE '%' || sqlc.narg(search) || '%'
  )
ORDER BY sp.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountStaffProfiles :one
SELECT COUNT(*)
FROM staff_profiles sp
JOIN users u ON sp.user_id = u.id
WHERE sp.institution_id = sqlc.arg(institution_id)
  AND (sqlc.narg(department_id)::INT IS NULL OR sp.department_id = sqlc.narg(department_id))
  AND (sqlc.narg(status)::TEXT IS NULL OR sp.status = sqlc.narg(status))
  AND (sqlc.narg(employment_type)::TEXT IS NULL OR sp.employment_type = sqlc.narg(employment_type))
  AND (
    sqlc.narg(search)::TEXT IS NULL OR
    u.full_name ILIKE '%' || sqlc.narg(search) || '%' OR
    sp.employee_id ILIKE '%' || sqlc.narg(search) || '%' OR
    sp.designation ILIKE '%' || sqlc.narg(search) || '%'
  );

-- name: CountStaffByStatus :many
SELECT status, COUNT(*) AS staff_count
FROM staff_profiles
WHERE institution_id = $1
GROUP BY status;

-- Teachers are staff whose role grants teaching delivery (as in
-- ListInstitutionTeachers); departments count those still on the payroll
-- name: GetStaffWorkforce :one
SELECT
    (SELECT COUNT(*) FROM staff_profiles sp JOIN users u ON sp.user_id = u.id
     WHERE sp.institution_id = $1 AND sp.status = 'active'
       AND EXISTS (
          SELECT 1 FROM roles r JOIN role_permissions rp ON rp.role_id = r.id
          WHERE r.id = u.role_id AND r.status = 'active'
            AND rp.permission_id IN ('attendance.mark', 'academics.grades', 'syllabus.deliver'))) AS active_teachers,
    (SELECT COUNT(DISTINCT sp.department_id) FROM staff_profiles sp
     WHERE sp.institution_id = $1 AND sp.status IN ('active', 'on_leave')) AS departments;

-- Coverage is the share of the current term's active sections with at least one subject taught
-- name: GetCourseCoverage :one
SELECT
    COUNT(*) AS active_sections,
    COUNT(*) FILTER (WHERE EXISTS (
        SELECT 1 FROM course_assignments ca
        WHERE ca.section_id = c.id AND ca.academic_term_id = c.academic_term_id AND ca.status = 'active'
    )) AS covered_sections,
    (SELECT COUNT(*) FROM course_assignments ca
     JOIN academic_terms ct ON ca.academic_term_id = ct.id
     WHERE ca.institution_id = $1 AND ca.status = 'active' AND ct.is_current = TRUE) AS active_assignments
FROM classes c
JOIN academic_terms t ON c.academic_term_id = t.id
WHERE c.institution_id = $1 AND c.status = 'active' AND t.is_current = TRUE;

-- name: GetStaffProfileByID :one
SELECT
    sp.id, sp.institution_id, sp.user_id, sp.employee_id, sp.designation,
    sp.qualification, sp.specialization, sp.department_id, sp.joining_date,
    sp.employment_type, sp.phone, sp.emergency_contact, sp.address, sp.status, sp.created_at,
    u.full_name, u.email, u.role,
    d.name AS department_name
FROM staff_profiles sp
JOIN users u ON sp.user_id = u.id
LEFT JOIN departments d ON sp.department_id = d.id
WHERE sp.id = $1 AND sp.institution_id = $2;

-- Locks the profile so concurrent updates and assignments see one consistent status
-- name: GetStaffForUpdate :one
SELECT * FROM staff_profiles
WHERE id = $1 AND institution_id = $2
FOR UPDATE;

-- name: GetStaffProfileByUserID :one
SELECT * FROM staff_profiles
WHERE user_id = $1;

-- name: CreateStaffProfile :one
INSERT INTO staff_profiles (
    institution_id, user_id, employee_id, designation, qualification,
    specialization, department_id, joining_date, employment_type,
    phone, emergency_contact, address, status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: UpdateStaffProfile :one
UPDATE staff_profiles SET
    employee_id = $3,
    designation = $4,
    qualification = $5,
    specialization = $6,
    department_id = $7,
    joining_date = $8,
    employment_type = $9,
    phone = $10,
    emergency_contact = $11,
    address = $12,
    status = $13,
    updated_at = NOW()
WHERE id = $1 AND institution_id = $2
RETURNING *;

-- Keeps the account's display title and department in step with the staff profile
-- name: UpdateStaffAccount :exec
UPDATE users SET full_name = $2, title = $3, department = $4
WHERE id = $1;

-- name: GetDepartmentByID :one
SELECT id, name FROM departments
WHERE id = $1 AND institution_id = $2;

-- name: ListTeacherHomerooms :many
SELECT
    c.id, c.name AS class_name, c.section_name, c.room_number,
    g.name AS grade_name, g.code AS grade_code,
    t.id AS term_id, t.name AS term_name, t.is_current,
    (SELECT COUNT(*) FROM class_enrolments ce WHERE ce.class_id = c.id) AS enrolled_count
FROM classes c
JOIN grades g ON c.grade_id = g.id
JOIN academic_terms t ON c.academic_term_id = t.id
WHERE c.institution_id = $1 AND c.teacher_id = $2
  AND c.status = 'active' AND t.status <> 'archived'
ORDER BY t.is_current DESC, g.level_order ASC, c.section_name ASC;

-- name: ListCourses :many
SELECT
    c.id, c.institution_id, c.name, c.code, c.department_id, c.description, c.credits, c.status, c.created_at,
    d.name AS department_name,
    (
        SELECT COUNT(*) FROM course_assignments ca
        JOIN academic_terms t ON ca.academic_term_id = t.id
        WHERE ca.course_id = c.id AND ca.status = 'active' AND t.is_current = TRUE
    ) AS active_assignments
FROM courses c
LEFT JOIN departments d ON c.department_id = d.id
WHERE c.institution_id = $1
ORDER BY c.name ASC;

-- name: GetCourse :one
SELECT id, institution_id, name, code, status
FROM courses
WHERE institution_id = $1 AND id = $2;

-- name: CreateCourse :one
INSERT INTO courses (
    institution_id, name, code, department_id, description, credits, status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetSectionForAssignment :one
SELECT c.id, c.academic_term_id, c.status, t.status AS term_status
FROM classes c
JOIN academic_terms t ON c.academic_term_id = t.id
WHERE c.institution_id = $1 AND c.id = $2;

-- name: ListCourseAssignmentsByTeacher :many
SELECT
    ca.id, ca.academic_term_id, ca.course_id, ca.section_id, ca.teacher_id, ca.periods_per_week, ca.status, ca.created_at,
    c.name AS course_name, c.code AS course_code,
    cl.name AS class_name, cl.section_name,
    g.name AS grade_name, g.code AS grade_code,
    at.name AS term_name, at.is_current AS term_is_current
FROM course_assignments ca
JOIN courses c ON ca.course_id = c.id
JOIN classes cl ON ca.section_id = cl.id
JOIN grades g ON cl.grade_id = g.id
JOIN academic_terms at ON ca.academic_term_id = at.id
WHERE ca.institution_id = $1 AND ca.teacher_id = $2
ORDER BY at.is_current DESC, at.start_date DESC, g.level_order ASC, cl.section_name ASC, c.name ASC;

-- name: CreateCourseAssignment :one
INSERT INTO course_assignments (
    institution_id, academic_term_id, course_id, section_id, teacher_id, periods_per_week, status
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- Returns what was removed, for the audit trail
-- name: DeleteCourseAssignment :one
DELETE FROM course_assignments
WHERE id = $1 AND institution_id = $2
RETURNING id, academic_term_id, course_id, section_id, teacher_id;

-- Demo seeding: like the student seeds, statements match accounts by local part on each
-- institution's own domain and skip rows that already exist.

-- name: ListInstitutionsWithoutCourses :many
SELECT i.id FROM institutions i
WHERE NOT EXISTS (SELECT 1 FROM courses c WHERE c.institution_id = i.id)
ORDER BY i.id;

-- name: GetDepartmentIDByName :one
SELECT id FROM departments
WHERE institution_id = $1 AND name = $2;

-- name: SeedDemoStaffProfiles :exec
INSERT INTO staff_profiles (
    institution_id, user_id, employee_id, designation, qualification, specialization,
    department_id, joining_date, employment_type, phone, emergency_contact, address
)
SELECT
    i.id, u.id, sqlc.arg(employee_id)::VARCHAR, sqlc.arg(designation)::VARCHAR,
    sqlc.arg(qualification)::VARCHAR, sqlc.arg(specialization)::VARCHAR, d.id,
    sqlc.arg(joining_date)::DATE, sqlc.arg(employment_type)::VARCHAR,
    sqlc.arg(phone)::VARCHAR, sqlc.arg(emergency_contact)::VARCHAR, sqlc.arg(address)::TEXT
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain
    AND u.institution_id = i.id AND u.role = sqlc.arg(role)::TEXT
LEFT JOIN departments d ON d.institution_id = i.id AND d.name = sqlc.arg(department_name)::TEXT
ON CONFLICT DO NOTHING;

-- Only teachers without any assignment are seeded, so removed demo assignments stay removed
-- name: SeedDemoCourseAssignments :exec
INSERT INTO course_assignments (
    institution_id, academic_term_id, course_id, section_id, teacher_id, periods_per_week
)
SELECT i.id, sec.academic_term_id, c.id, sec.id, u.id, sqlc.arg(periods_per_week)::INT
FROM institutions i
JOIN users u ON u.email = sqlc.arg(local_part)::TEXT || '@' || i.domain
    AND u.institution_id = i.id AND u.role = 'teacher'
JOIN staff_profiles sp ON sp.user_id = u.id
JOIN courses c ON c.institution_id = i.id AND c.code = ANY(sqlc.arg(course_codes)::TEXT[])
JOIN grades g ON g.institution_id = i.id AND g.code = sqlc.arg(grade_code)::VARCHAR
JOIN classes sec ON sec.institution_id = i.id AND sec.grade_id = g.id
    AND sec.section_name = sqlc.arg(section_name)::VARCHAR
JOIN academic_terms t ON sec.academic_term_id = t.id AND t.is_current = TRUE
WHERE NOT EXISTS (SELECT 1 FROM course_assignments x WHERE x.teacher_id = u.id)
ON CONFLICT DO NOTHING;
