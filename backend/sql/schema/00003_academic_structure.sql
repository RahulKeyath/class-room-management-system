-- +goose Up

-- 1. Academic Terms / Semesters
CREATE TABLE IF NOT EXISTS academic_terms (
    id             SERIAL PRIMARY KEY,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    name           VARCHAR(100) NOT NULL,
    code           VARCHAR(50) NOT NULL,
    start_date     DATE NOT NULL,
    end_date       DATE NOT NULL,
    is_current     BOOLEAN NOT NULL DEFAULT FALSE,
    status         VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'upcoming', 'archived')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_terms_institution_code UNIQUE (institution_id, code)
);

-- Kernel guarantee: exactly one current term per institution
CREATE UNIQUE INDEX IF NOT EXISTS uq_current_term_per_institution
ON academic_terms (institution_id) WHERE is_current = TRUE;

CREATE INDEX IF NOT EXISTS idx_terms_institution_status ON academic_terms(institution_id, status);

-- 2. Grades / Standards / Year Levels
CREATE TABLE IF NOT EXISTS grades (
    id             SERIAL PRIMARY KEY,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    name           VARCHAR(100) NOT NULL,
    code           VARCHAR(50) NOT NULL,
    level_order    INTEGER NOT NULL DEFAULT 1,
    curriculum     VARCHAR(100) NOT NULL DEFAULT 'General',
    description    TEXT DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_grades_institution_code UNIQUE (institution_id, code),
    CONSTRAINT uq_grades_institution_order UNIQUE (institution_id, level_order)
);

CREATE INDEX IF NOT EXISTS idx_grades_institution_order ON grades(institution_id, level_order ASC);

-- 3. Enhance existing classes table to represent Class Sections
ALTER TABLE classes ADD COLUMN IF NOT EXISTS institution_id INTEGER REFERENCES institutions(id) ON DELETE CASCADE;
ALTER TABLE classes ADD COLUMN IF NOT EXISTS academic_term_id INTEGER REFERENCES academic_terms(id) ON DELETE CASCADE;
ALTER TABLE classes ADD COLUMN IF NOT EXISTS grade_id INTEGER REFERENCES grades(id) ON DELETE CASCADE;
ALTER TABLE classes ADD COLUMN IF NOT EXISTS section_name VARCHAR(50) NOT NULL DEFAULT 'A';
ALTER TABLE classes ADD COLUMN IF NOT EXISTS room_number VARCHAR(50) NOT NULL DEFAULT '';
ALTER TABLE classes ADD COLUMN IF NOT EXISTS capacity INTEGER NOT NULL DEFAULT 40;
ALTER TABLE classes ADD COLUMN IF NOT EXISTS status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived'));
ALTER TABLE classes ALTER COLUMN teacher_id DROP NOT NULL;

CREATE INDEX IF NOT EXISTS idx_classes_institution_term ON classes(institution_id, academic_term_id);
CREATE INDEX IF NOT EXISTS idx_classes_grade ON classes(grade_id);

-- A section name is unique within its grade and term; legacy classes have NULLs and never collide
CREATE UNIQUE INDEX IF NOT EXISTS uq_classes_term_grade_section ON classes(academic_term_id, grade_id, section_name);

-- Rows inserted with explicit ids leave the sequence behind, which would make new inserts collide
SELECT setval(pg_get_serial_sequence('classes', 'id'), COALESCE(MAX(id), 1), MAX(id) IS NOT NULL) FROM classes;

-- +goose Down
DROP TABLE IF EXISTS academic_terms CASCADE;
DROP TABLE IF EXISTS grades CASCADE;
ALTER TABLE classes DROP COLUMN IF EXISTS status;
ALTER TABLE classes DROP COLUMN IF EXISTS capacity;
ALTER TABLE classes DROP COLUMN IF EXISTS room_number;
ALTER TABLE classes DROP COLUMN IF EXISTS section_name;
ALTER TABLE classes DROP COLUMN IF EXISTS grade_id;
ALTER TABLE classes DROP COLUMN IF EXISTS academic_term_id;
ALTER TABLE classes DROP COLUMN IF EXISTS institution_id;
