-- +goose Up

-- 1. Directory searches match '%term%' anywhere in names and identifiers,
-- which a b-tree cannot serve; trigram GIN indexes can, ILIKE included.
-- pg_trgm is a trusted extension, so a database owner may create it.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_users_full_name_trgm ON users USING gin (full_name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_students_admission_trgm ON students USING gin (admission_number gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_students_roll_trgm ON students USING gin (roll_number gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_staff_emp_id_trgm ON staff_profiles USING gin (employee_id gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_staff_designation_trgm ON staff_profiles USING gin (designation gin_trgm_ops);

-- 2. A student's enrolments (class_id lookups are served by UNIQUE (class_id, student_id)).
CREATE INDEX IF NOT EXISTS idx_class_enrolments_student ON class_enrolments (student_id);

-- 3. Grade-wide assessments of a term by status.
CREATE INDEX IF NOT EXISTS idx_assessments_grade_term_status
ON assessments (institution_id, grade_id, academic_term_id, status);

-- +goose Down
DROP INDEX IF EXISTS idx_assessments_grade_term_status;
DROP INDEX IF EXISTS idx_class_enrolments_student;
DROP INDEX IF EXISTS idx_staff_designation_trgm;
DROP INDEX IF EXISTS idx_staff_emp_id_trgm;
DROP INDEX IF EXISTS idx_students_roll_trgm;
DROP INDEX IF EXISTS idx_students_admission_trgm;
DROP INDEX IF EXISTS idx_users_full_name_trgm;
-- The extension is left installed: other objects may have come to depend on it.
