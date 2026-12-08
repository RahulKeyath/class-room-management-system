-- +goose Up

-- Tests, exams and events, booked into classrooms and campus areas
-- (package scheduling).
--
-- A booking is one row of scheduled_events, however many people it is for,
-- with the few selectors it is addressed by (scheduled_event_targets, as
-- announcement_targets): grades, sections, roles, students or accounts. Who
-- it is for is worked out when they read, so booking an exam for a whole
-- grade writes two rows, not one per student.
--
-- Double bookings are refused by PostgreSQL itself: two confirmed bookings
-- (scheduled or completed) of one venue, or of one supervisor, may never
-- overlap in time. The exclusion constraints decide between concurrent
-- writers, so no check-then-insert race can let both through. Drafts and
-- cancelled bookings hold nothing.

CREATE EXTENSION IF NOT EXISTS btree_gist;

-- What a booking's assessment link references: an assessment of the
-- booking's own institution, even where row-level security is bypassed
ALTER TABLE assessments
    DROP CONSTRAINT IF EXISTS uq_assessments_id_institution;
ALTER TABLE assessments
    ADD CONSTRAINT uq_assessments_id_institution UNIQUE (id, institution_id);

-- Classrooms, exam halls, labs and campus areas
CREATE TABLE IF NOT EXISTS venues (
    id             BIGSERIAL PRIMARY KEY,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    name           VARCHAR(100) NOT NULL,
    -- Trimmed and upper-cased (as a timetable's room_number is matched)
    code           VARCHAR(50) NOT NULL,
    venue_type     VARCHAR(24) NOT NULL DEFAULT 'classroom'
                       CHECK (venue_type IN ('classroom', 'exam_hall', 'lab', 'auditorium', 'ground', 'library', 'other')),
    building       VARCHAR(80) NOT NULL DEFAULT '',
    floor          VARCHAR(40) NOT NULL DEFAULT '',
    capacity       INTEGER NOT NULL DEFAULT 40 CHECK (capacity > 0 AND capacity <= 50000),
    notes          VARCHAR(500) NOT NULL DEFAULT '',
    status         VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_venues_code_normalized CHECK (code <> '' AND code = UPPER(BTRIM(code))),
    CONSTRAINT uq_venues_id_institution UNIQUE (id, institution_id),
    CONSTRAINT uq_venues_institution_code UNIQUE (institution_id, code)
);

-- The venue pickers and the availability board: an institution's active
-- venues by name
CREATE INDEX IF NOT EXISTS idx_venues_inst_status ON venues (institution_id, status, name, id);

-- The rooms the timetable already uses become selectable classrooms, so an
-- institution with a timetable has venues from the start. A list of rooms in
-- one field ("121, 221") is not a room, and is left out.
INSERT INTO venues (institution_id, name, code, venue_type, capacity)
SELECT r.institution_id, LEFT(MIN(r.room), 100), LEFT(UPPER(r.room), 50), 'classroom',
       LEAST(GREATEST(COALESCE(MAX(r.capacity), 40), 1), 50000)
FROM (
    SELECT c.institution_id, BTRIM(c.room_number) AS room, c.capacity
    FROM classes c
    WHERE c.institution_id IS NOT NULL AND BTRIM(c.room_number) <> ''
    UNION ALL
    SELECT ts.institution_id, BTRIM(ts.room_number), c.capacity
    FROM timetable_slots ts
    LEFT JOIN classes c ON c.id = ts.section_id
    WHERE BTRIM(ts.room_number) <> ''
) r
WHERE POSITION(',' IN r.room) = 0
GROUP BY r.institution_id, UPPER(r.room)
ON CONFLICT DO NOTHING;

-- Tests, exams and events
CREATE TABLE IF NOT EXISTS scheduled_events (
    id                  BIGSERIAL PRIMARY KEY,
    institution_id      INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    academic_term_id    INTEGER REFERENCES academic_terms(id) ON DELETE SET NULL,
    event_type          VARCHAR(24) NOT NULL CHECK (event_type IN ('test', 'exam', 'event')),
    title               VARCHAR(160) NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    venue_id            BIGINT NOT NULL,
    starts_at           TIMESTAMPTZ NOT NULL,
    ends_at             TIMESTAMPTZ NOT NULL,
    -- The booker's UTC offset when it was written, in minutes: its local
    -- day and times (the timetable check, the alert's wording)
    utc_offset_minutes  INTEGER NOT NULL DEFAULT 0 CHECK (utc_offset_minutes BETWEEN -840 AND 840),
    status              VARCHAR(24) NOT NULL DEFAULT 'scheduled'
                            CHECK (status IN ('draft', 'scheduled', 'cancelled', 'completed')),
    audience_type       VARCHAR(24) NOT NULL
                            CHECK (audience_type IN ('school', 'roles', 'grades', 'sections', 'individuals')),
    recipient_group     VARCHAR(24) NOT NULL DEFAULT 'students_and_parents'
                            CHECK (recipient_group IN ('students_and_parents', 'students', 'parents', 'all')),
    course_id           INTEGER REFERENCES courses(id) ON DELETE SET NULL,
    assessment_id       BIGINT,
    supervisor_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_by_user_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    cancelled_at        TIMESTAMPTZ,
    cancellation_reason VARCHAR(255) NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- What the composite foreign keys below (and the selectors') reference
    CONSTRAINT uq_scheduled_events_id_institution UNIQUE (id, institution_id),
    -- A booking's venue and assessment are its own institution's
    CONSTRAINT fk_scheduled_events_venue FOREIGN KEY (venue_id, institution_id)
        REFERENCES venues (id, institution_id) ON DELETE RESTRICT,
    CONSTRAINT fk_scheduled_events_assessment FOREIGN KEY (assessment_id, institution_id)
        REFERENCES assessments (id, institution_id) ON DELETE SET NULL (assessment_id),
    CONSTRAINT chk_scheduled_events_window
        CHECK (ends_at > starts_at AND ends_at - starts_at <= INTERVAL '14 days'),
    CONSTRAINT chk_scheduled_events_cancelled
        CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL)),
    -- Grades and sections reach learners and their guardians; roles reach the
    -- accounts holding them; a school or a list of people may reach anyone
    -- (as chk_announcements_audience_recipients)
    CONSTRAINT chk_scheduled_events_audience_recipients CHECK (
        (audience_type IN ('grades', 'sections') AND recipient_group IN ('students_and_parents', 'students', 'parents'))
        OR (audience_type = 'roles' AND recipient_group = 'all')
        OR audience_type IN ('school', 'individuals')
    )
);

-- Only confirmed bookings hold their venue and supervisor: no two of them
-- may overlap, back-to-back ([09:00, 10:00) and [10:00, 11:00)) allowed
ALTER TABLE scheduled_events
    ADD CONSTRAINT ex_scheduled_events_venue_time
    EXCLUDE USING gist (
        institution_id WITH =,
        venue_id WITH =,
        tstzrange(starts_at, ends_at, '[)') WITH &&
    )
    WHERE (status IN ('scheduled', 'completed'));

ALTER TABLE scheduled_events
    ADD CONSTRAINT ex_scheduled_events_supervisor_time
    EXCLUDE USING gist (
        institution_id WITH =,
        supervisor_user_id WITH =,
        tstzrange(starts_at, ends_at, '[)') WITH &&
    )
    WHERE (supervisor_user_id IS NOT NULL AND status IN ('scheduled', 'completed'));

-- The schedule board, in time order, cut on (starts_at, id). A booking lasts
-- at most 14 days, so a window's overlaps start within 14 days before it: a
-- bounded range of these, never a scan of the whole history.
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_starts
    ON scheduled_events (institution_id, starts_at ASC, id ASC);
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_status_starts
    ON scheduled_events (institution_id, status, starts_at ASC, id ASC);
-- The school-wide part of every account's own schedule
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_school
    ON scheduled_events (institution_id, starts_at ASC, id ASC)
    WHERE audience_type = 'school' AND status <> 'draft';
-- A venue's confirmed bookings in a window (availability, conflicts)
CREATE INDEX IF NOT EXISTS idx_scheduled_events_venue_window
    ON scheduled_events (institution_id, venue_id, starts_at, ends_at)
    WHERE status IN ('scheduled', 'completed');
-- A supervisor's duties, and an author's own bookings
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_supervisor
    ON scheduled_events (institution_id, supervisor_user_id, starts_at)
    WHERE supervisor_user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_creator
    ON scheduled_events (institution_id, created_by_user_id, starts_at, id);

-- A selector's institution is its booking's: the composite key refuses a row
-- hung off another institution's booking even where RLS is bypassed
CREATE TABLE IF NOT EXISTS scheduled_event_targets (
    id             BIGSERIAL PRIMARY KEY,
    event_id       BIGINT NOT NULL,
    institution_id INTEGER NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    target_type    VARCHAR(16) NOT NULL CHECK (target_type IN ('grade', 'section', 'role', 'student', 'user')),
    target_id      BIGINT NOT NULL,
    UNIQUE (event_id, target_type, target_id),
    FOREIGN KEY (event_id, institution_id)
        REFERENCES scheduled_events (id, institution_id) ON DELETE CASCADE
);
-- Whether a booking is for a grade, section, role or person
CREATE INDEX IF NOT EXISTS idx_scheduled_event_targets_lookup
    ON scheduled_event_targets (institution_id, target_type, target_id, event_id);
-- A booking's selectors (the composite key's referencing side too)
CREATE INDEX IF NOT EXISTS idx_scheduled_event_targets_event
    ON scheduled_event_targets (event_id);

-- Each institution sees its own rows only (as migration 00013)
-- +goose StatementBegin
DO $$
DECLARE
    t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY['venues', 'scheduled_events', 'scheduled_event_targets'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I
                USING (app_rls_bypass() OR institution_id = app_current_institution_id())
                WITH CHECK (app_rls_bypass() OR institution_id = app_current_institution_id())',
            t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The permissions (rbac.Catalog; startup seeding upserts the same rows)
INSERT INTO permissions (id, name, description, category) VALUES
    ('scheduling.self', 'My Exam & Event Schedule', 'See upcoming tests, exams and events scheduled for you, your classes or your wards, and duties assigned to you.', 'Scheduling'),
    ('scheduling.view', 'View Schedules & Campus Venues', 'Browse the institution''s test, exam and event calendar and check classroom and area availability.', 'Scheduling'),
    ('scheduling.book', 'Schedule Tests, Exams & Events', 'Schedule tests, exams and events for classes and students you teach inside available classrooms or areas.', 'Scheduling'),
    ('scheduling.manage', 'Manage Campus Venues & Scheduling', 'Create and manage classrooms and areas, book school-wide or cross-grade exams and events, assign supervisors and modify any booking.', 'Scheduling')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- The standard roles get them as freshly registered institutions' do
-- (role.DefaultInitialRoles); custom roles are left as their institution set them
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'scheduling.self'),
    ('admin', 'scheduling.view'),
    ('admin', 'scheduling.manage'),
    ('staff', 'scheduling.view'),
    ('staff', 'scheduling.manage'),
    ('exam_coordinator', 'scheduling.view'),
    ('exam_coordinator', 'scheduling.manage'),
    ('teacher', 'scheduling.self'),
    ('teacher', 'scheduling.view'),
    ('teacher', 'scheduling.book'),
    ('student', 'scheduling.self'),
    ('parent', 'scheduling.self')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- +goose Down

-- Every grant of them goes too (role_permissions cascades)
DELETE FROM permissions WHERE id IN ('scheduling.self', 'scheduling.view', 'scheduling.book', 'scheduling.manage');

DROP TABLE IF EXISTS scheduled_event_targets;
DROP TABLE IF EXISTS scheduled_events;
DROP TABLE IF EXISTS venues;

ALTER TABLE assessments DROP CONSTRAINT IF EXISTS uq_assessments_id_institution;
