-- +goose Up

-- 1. Daily Bell Schedule / Period Definitions
CREATE TABLE IF NOT EXISTS timetable_periods (
    id             SERIAL PRIMARY KEY,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    name           VARCHAR(50) NOT NULL,
    period_number  INTEGER NOT NULL,
    start_time     TIME NOT NULL,
    end_time       TIME NOT NULL,
    is_break       BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order     INTEGER NOT NULL DEFAULT 1,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_periods_institution_number UNIQUE (institution_id, period_number),
    CONSTRAINT chk_period_times CHECK (end_time > start_time)
);

CREATE INDEX IF NOT EXISTS idx_periods_institution_sort ON timetable_periods(institution_id, sort_order ASC);

-- 2. Weekly Timetable Slots
CREATE TABLE IF NOT EXISTS timetable_slots (
    id                 BIGSERIAL PRIMARY KEY,
    institution_id     INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id   INTEGER NOT NULL REFERENCES academic_terms(id) ON DELETE CASCADE,
    section_id         BIGINT NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
    day_of_week        SMALLINT NOT NULL CHECK (day_of_week BETWEEN 1 AND 7), -- 1 = Monday, 5 = Friday, 6 = Saturday
    period_id          INTEGER NOT NULL REFERENCES timetable_periods(id) ON DELETE CASCADE,
    course_id          INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    teacher_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    room_number        VARCHAR(50) NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Kernel guarantees: a section, teacher or room is booked at most once per term, day and period
CREATE UNIQUE INDEX IF NOT EXISTS uq_timetable_section_slot
ON timetable_slots (academic_term_id, day_of_week, period_id, section_id);

CREATE UNIQUE INDEX IF NOT EXISTS uq_timetable_teacher_slot
ON timetable_slots (academic_term_id, day_of_week, period_id, teacher_id);

CREATE UNIQUE INDEX IF NOT EXISTS uq_timetable_room_slot
ON timetable_slots (academic_term_id, day_of_week, period_id, room_number)
WHERE room_number <> '';

CREATE INDEX IF NOT EXISTS idx_timetable_section_day
ON timetable_slots(institution_id, academic_term_id, section_id, day_of_week);

CREATE INDEX IF NOT EXISTS idx_timetable_teacher_day
ON timetable_slots(institution_id, academic_term_id, teacher_id, day_of_week);

-- +goose Down
DROP TABLE IF EXISTS timetable_slots CASCADE;
DROP TABLE IF EXISTS timetable_periods CASCADE;
