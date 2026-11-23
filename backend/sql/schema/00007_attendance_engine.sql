-- +goose Up

-- 1. Drop the legacy attendance stub, which was keyed by class and user rather than institution
DROP TABLE IF EXISTS attendance_records CASCADE;

-- 2. Multi-tenant attendance: daily homeroom records have no period, subject records name one
CREATE TABLE IF NOT EXISTS attendance_records (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER NOT NULL REFERENCES academic_terms(id) ON DELETE CASCADE,
    section_id         BIGINT NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
    student_id         BIGINT NOT NULL REFERENCES students(id) ON DELETE CASCADE,
    date               DATE NOT NULL,
    period_id          INTEGER REFERENCES timetable_periods(id) ON DELETE CASCADE,
    status             VARCHAR(20) NOT NULL CHECK (status IN ('present', 'absent', 'late', 'excused')),
    marked_by_user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    remarks            VARCHAR(255) NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Kernel guarantees: one daily record per student and day, one record per student, day and period
CREATE UNIQUE INDEX IF NOT EXISTS uq_attendance_daily
ON attendance_records (institution_id, section_id, student_id, date)
WHERE period_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_attendance_period
ON attendance_records (institution_id, section_id, student_id, date, period_id)
WHERE period_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_attendance_lookup
ON attendance_records (institution_id, section_id, date, period_id);

CREATE INDEX IF NOT EXISTS idx_attendance_student_analytics
ON attendance_records (institution_id, student_id, academic_term_id, date);

CREATE INDEX IF NOT EXISTS idx_attendance_term_summary
ON attendance_records (institution_id, academic_term_id, date);

-- +goose Down
DROP TABLE IF EXISTS attendance_records CASCADE;

-- Restore the legacy stub so 00001's shape is intact after rolling back
CREATE TABLE IF NOT EXISTS attendance_records (
    id          BIGSERIAL PRIMARY KEY,
    class_id    BIGINT    NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
    student_id  BIGINT    NOT NULL REFERENCES users(id)   ON DELETE CASCADE,
    date        DATE      NOT NULL,
    status      TEXT      NOT NULL CHECK (status IN ('present', 'absent', 'late', 'excused')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (class_id, student_id, date)
);
