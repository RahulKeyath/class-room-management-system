-- +goose Up

-- Indexes for the dashboard summary and the queries behind it, sized for many
-- institutions with large student bodies. Every one leads with institution_id,
-- as row-level security scopes every query to one institution.

-- Active enrollment lookups by section/grade inside an institution: the
-- student counts of ListAssessments and the dashboard's teacher assessments
CREATE INDEX IF NOT EXISTS idx_students_active_inst_section_grade
ON students (institution_id, section_id, grade_id)
WHERE enrollment_status = 'active';

-- Completed assessments ordered by publication time for the 24h "New result"
-- feed and analytics
CREATE INDEX IF NOT EXISTS idx_assessments_inst_term_released
ON assessments (institution_id, academic_term_id, results_released_at DESC)
WHERE status = 'completed';

-- Daily homeroom attendance summaries and at-risk scans (period_id IS NULL)
CREATE INDEX IF NOT EXISTS idx_attendance_homeroom_term_date
ON attendance_records (institution_id, academic_term_id, date, section_id)
WHERE period_id IS NULL;

-- Guardian -> student lookups on parent portal loads, within the institution
-- row-level security scopes them to
CREATE INDEX IF NOT EXISTS idx_guardians_inst_user
ON guardians (institution_id, user_id);

-- +goose Down
DROP INDEX IF EXISTS idx_guardians_inst_user;
DROP INDEX IF EXISTS idx_attendance_homeroom_term_date;
DROP INDEX IF EXISTS idx_assessments_inst_term_released;
DROP INDEX IF EXISTS idx_students_active_inst_section_grade;
