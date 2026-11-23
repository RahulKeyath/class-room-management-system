-- +goose Up

-- 1. Student Profiles
CREATE TABLE IF NOT EXISTS students (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    user_id            BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    admission_number   VARCHAR(50) NOT NULL,
    roll_number        VARCHAR(50) DEFAULT '',
    grade_id           INTEGER REFERENCES grades(id) ON DELETE SET NULL,
    section_id         BIGINT REFERENCES classes(id) ON DELETE SET NULL,
    date_of_birth      DATE,
    gender             VARCHAR(20) NOT NULL DEFAULT 'unspecified',
    blood_group        VARCHAR(10) DEFAULT '',
    emergency_contact  VARCHAR(50) NOT NULL DEFAULT '',
    address            TEXT DEFAULT '',
    enrollment_status  VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (enrollment_status IN ('active', 'inactive', 'graduated', 'transferred')),
    enrolled_at        DATE NOT NULL DEFAULT CURRENT_DATE,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_students_institution_admission UNIQUE (institution_id, admission_number)
);

CREATE INDEX IF NOT EXISTS idx_students_institution_status ON students(institution_id, enrollment_status);
CREATE INDEX IF NOT EXISTS idx_students_institution_grade_section ON students(institution_id, grade_id, section_id);

-- 2. Guardian (Parent) Profiles
CREATE TABLE IF NOT EXISTS guardians (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    user_id            BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    relationship       VARCHAR(50) NOT NULL DEFAULT 'guardian',
    occupation         VARCHAR(100) DEFAULT '',
    phone              VARCHAR(50) NOT NULL,
    alternate_phone    VARCHAR(50) DEFAULT '',
    address            TEXT DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_guardians_institution_phone ON guardians(institution_id, phone);

-- 3. Student-Guardian Junction (Many-to-Many for Siblings & Co-Guardians)
CREATE TABLE IF NOT EXISTS student_guardians (
    id                 BIGSERIAL PRIMARY KEY,
    student_id         BIGINT NOT NULL REFERENCES students(id) ON DELETE CASCADE,
    guardian_id        BIGINT NOT NULL REFERENCES guardians(id) ON DELETE CASCADE,
    is_primary         BOOLEAN NOT NULL DEFAULT TRUE,
    can_pickup         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_student_guardian UNIQUE (student_id, guardian_id)
);

CREATE INDEX IF NOT EXISTS idx_student_guardians_student ON student_guardians(student_id);
CREATE INDEX IF NOT EXISTS idx_student_guardians_guardian ON student_guardians(guardian_id);

-- Kernel guarantee: at most one primary guardian per student
CREATE UNIQUE INDEX IF NOT EXISTS uq_student_primary_guardian
ON student_guardians (student_id) WHERE is_primary = TRUE;

-- +goose Down
DROP TABLE IF EXISTS student_guardians CASCADE;
DROP TABLE IF EXISTS guardians CASCADE;
DROP TABLE IF EXISTS students CASCADE;
