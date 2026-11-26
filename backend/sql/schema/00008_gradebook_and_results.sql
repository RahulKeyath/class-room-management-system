-- +goose Up

-- 1. Assessments: exams, unit tests, quizzes and projects of a course in a term,
-- set for one section or, when section_id is NULL, for every section of a grade
CREATE TABLE IF NOT EXISTS assessments (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER NOT NULL REFERENCES academic_terms(id) ON DELETE CASCADE,
    grade_id           INTEGER NOT NULL REFERENCES grades(id) ON DELETE CASCADE,
    section_id         BIGINT REFERENCES classes(id) ON DELETE CASCADE,
    course_id          INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    title              VARCHAR(150) NOT NULL,
    assessment_type    VARCHAR(50) NOT NULL DEFAULT 'exam' CHECK (assessment_type IN ('exam', 'midterm', 'final', 'quiz', 'assignment', 'project')),
    total_marks        NUMERIC(5,2) NOT NULL DEFAULT 100.00 CHECK (total_marks > 0),
    passing_marks      NUMERIC(5,2) NOT NULL DEFAULT 40.00 CHECK (passing_marks >= 0 AND passing_marks <= total_marks),
    weight_percentage  NUMERIC(5,2) NOT NULL DEFAULT 100.00 CHECK (weight_percentage > 0 AND weight_percentage <= 100),
    assessment_date    DATE NOT NULL,
    status             VARCHAR(20) NOT NULL DEFAULT 'published' CHECK (status IN ('draft', 'published', 'completed')),
    created_by_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Student results: marks (NULL until graded), absence, the derived letter grade and remarks
CREATE TABLE IF NOT EXISTS assessment_results (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    assessment_id      BIGINT NOT NULL REFERENCES assessments(id) ON DELETE CASCADE,
    student_id         BIGINT NOT NULL REFERENCES students(id) ON DELETE CASCADE,
    marks_obtained     NUMERIC(5,2) CHECK (marks_obtained IS NULL OR marks_obtained >= 0),
    is_absent          BOOLEAN NOT NULL DEFAULT FALSE,
    grade              VARCHAR(10) NOT NULL DEFAULT '',
    remarks            VARCHAR(255) NOT NULL DEFAULT '',
    graded_by_user_id  BIGINT REFERENCES users(id) ON DELETE RESTRICT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_assessment_student UNIQUE (institution_id, assessment_id, student_id),
    -- An absent student has no marks
    CONSTRAINT chk_absent_without_marks CHECK (NOT is_absent OR marks_obtained IS NULL)
);

CREATE INDEX IF NOT EXISTS idx_assessments_term_section ON assessments (institution_id, academic_term_id, section_id, course_id);
CREATE INDEX IF NOT EXISTS idx_assessments_grade_course ON assessments (institution_id, grade_id, course_id);
CREATE INDEX IF NOT EXISTS idx_results_student_lookup ON assessment_results (institution_id, student_id);
CREATE INDEX IF NOT EXISTS idx_results_assessment_lookup ON assessment_results (institution_id, assessment_id);

-- +goose Down
DROP TABLE IF EXISTS assessment_results CASCADE;
DROP TABLE IF EXISTS assessments CASCADE;
