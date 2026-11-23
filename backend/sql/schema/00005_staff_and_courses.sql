-- +goose Up

-- 1. Courses / Subjects Catalog
CREATE TABLE IF NOT EXISTS courses (
    id             SERIAL PRIMARY KEY,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    name           VARCHAR(100) NOT NULL,
    code           VARCHAR(50) NOT NULL,
    department_id  INTEGER REFERENCES departments(id) ON DELETE SET NULL,
    description    TEXT DEFAULT '',
    credits        NUMERIC(3,1) NOT NULL DEFAULT 1.0,
    status         VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_courses_institution_code UNIQUE (institution_id, code)
);

CREATE INDEX IF NOT EXISTS idx_courses_institution_status ON courses(institution_id, status);
CREATE INDEX IF NOT EXISTS idx_courses_department ON courses(department_id);

-- 2. Staff & Faculty Profiles
CREATE TABLE IF NOT EXISTS staff_profiles (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    user_id            BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    employee_id        VARCHAR(50) NOT NULL,
    designation        VARCHAR(100) NOT NULL DEFAULT 'Faculty Member',
    qualification      VARCHAR(255) DEFAULT '',
    specialization     VARCHAR(255) DEFAULT '',
    department_id      INTEGER REFERENCES departments(id) ON DELETE SET NULL,
    joining_date       DATE NOT NULL DEFAULT CURRENT_DATE,
    employment_type    VARCHAR(50) NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'visiting')),
    phone              VARCHAR(50) NOT NULL DEFAULT '',
    emergency_contact  VARCHAR(50) NOT NULL DEFAULT '',
    address            TEXT DEFAULT '',
    status             VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'on_leave', 'resigned', 'retired')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_staff_institution_employee_id UNIQUE (institution_id, employee_id)
);

CREATE INDEX IF NOT EXISTS idx_staff_institution_status ON staff_profiles(institution_id, status);
CREATE INDEX IF NOT EXISTS idx_staff_institution_dept ON staff_profiles(institution_id, department_id);

-- 3. Teacher Course Assignments (Subject assignments per class section and term)
CREATE TABLE IF NOT EXISTS course_assignments (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER NOT NULL REFERENCES academic_terms(id) ON DELETE CASCADE,
    course_id          INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    section_id         BIGINT NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
    teacher_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    periods_per_week   INTEGER NOT NULL DEFAULT 4 CHECK (periods_per_week > 0 AND periods_per_week <= 30),
    status             VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'cancelled')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_term_course_section UNIQUE (academic_term_id, course_id, section_id)
);

CREATE INDEX IF NOT EXISTS idx_course_assignments_teacher ON course_assignments(institution_id, teacher_id, academic_term_id);
CREATE INDEX IF NOT EXISTS idx_course_assignments_section ON course_assignments(section_id, academic_term_id);

-- +goose Down
DROP TABLE IF EXISTS course_assignments CASCADE;
DROP TABLE IF EXISTS staff_profiles CASCADE;
DROP TABLE IF EXISTS courses CASCADE;
