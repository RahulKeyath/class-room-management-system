-- +goose Up

-- Tests and examinations get a module of their own (/exams, permissions
-- exams.*), apart from campus events and venues (/schedules, scheduling.*).
--
-- They still share one table, scheduled_events, and its exclusion
-- constraints: a classroom or exam hall is one room whatever is booked into
-- it, so an exam and an event can never hold it at once, decided by
-- PostgreSQL between concurrent writers as before. The split is in who may
-- do what (the permissions below), the routes, and the pages.

-- Each module reads its own types only: the board, its status filter and
-- the exam summary's counts are ranges of these. The summary's other columns
-- are included so its counts are read from the index alone.
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_type_status_start
    ON scheduled_events (institution_id, event_type, status, starts_at, id)
    INCLUDE (ends_at, venue_id, created_by_user_id);
-- A module's board unfiltered by status (the board lists cancelled bookings
-- too, so this one is not partial)
CREATE INDEX IF NOT EXISTS idx_scheduled_events_inst_type_start
    ON scheduled_events (institution_id, event_type, starts_at, id);

-- The permissions (rbac.Catalog; startup seeding upserts the same rows).
-- scheduling.* keep their ids and grants, and now read as campus events and
-- venues.
INSERT INTO permissions (id, name, description, category) VALUES
    ('scheduling.self', 'My Campus Events Schedule', 'See upcoming campus events scheduled for you, your classes or your wards, and duties assigned to you.', 'Scheduling'),
    ('scheduling.view', 'View Event Calendar & Campus Venues', 'Browse the institution''s campus event calendar and inspect classroom and area availability.', 'Scheduling'),
    ('scheduling.book', 'Schedule Campus Events', 'Schedule campus events for sections and students you teach in available classrooms or areas.', 'Scheduling'),
    ('scheduling.manage', 'Manage Campus Venues & Events', 'Create and manage classrooms, exam halls and areas, book school-wide events, assign coordinators and modify any event booking.', 'Scheduling'),
    ('exams.self', 'My Exam Schedule', 'View tests and examinations scheduled for you, your taught classes, or your wards, and invigilation duties assigned to you.', 'Examinations'),
    ('exams.view', 'View Examination Board & Hall Availability', 'Browse the institution''s test and examination schedule board and inspect classroom and exam hall availability.', 'Examinations'),
    ('exams.book', 'Schedule & Manage Own Tests & Exams', 'Schedule tests and exams for taught sections and students in available classrooms or halls, and modify or delete own exam bookings.', 'Examinations'),
    ('exams.manage', 'Manage All Examinations', 'Schedule tests and exams for any audience, assign invigilators, and edit, cancel, or delete any examination booking.', 'Examinations')
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category;

-- The standard roles get them as freshly registered institutions' do
-- (role.DefaultInitialRoles). Custom roles are left as their institution set
-- them, and no scheduling.* grant is taken from anyone.
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, g.permission_id
FROM roles r
JOIN (VALUES
    ('admin', 'exams.self'),
    ('admin', 'exams.view'),
    ('admin', 'exams.manage'),
    ('staff', 'exams.view'),
    ('staff', 'exams.manage'),
    ('exam_coordinator', 'exams.view'),
    ('exam_coordinator', 'exams.manage'),
    ('teacher', 'exams.self'),
    ('teacher', 'exams.view'),
    ('teacher', 'exams.book'),
    ('student', 'exams.self'),
    ('parent', 'exams.self')
) AS g(slug, permission_id) ON g.slug = r.slug
ON CONFLICT DO NOTHING;

-- Alerts already raised for tests and exams open the exams page now
UPDATE announcements a
SET link_path = '/exams'
FROM scheduled_events e
WHERE a.institution_id = e.institution_id
  AND a.dedupe_key = 'schedule_event:' || e.id
  AND e.event_type IN ('test', 'exam')
  AND a.link_path = '/schedules';

-- +goose Down

UPDATE announcements a
SET link_path = '/schedules'
FROM scheduled_events e
WHERE a.institution_id = e.institution_id
  AND a.dedupe_key = 'schedule_event:' || e.id
  AND a.link_path = '/exams';

-- Every grant of them goes too (role_permissions cascades)
DELETE FROM permissions WHERE id IN ('exams.self', 'exams.view', 'exams.book', 'exams.manage');

-- scheduling.* as migration 00027 named them
UPDATE permissions AS p
SET name = v.name, description = v.description
FROM (VALUES
    ('scheduling.self', 'My Exam & Event Schedule', 'See upcoming tests, exams and events scheduled for you, your classes or your wards, and duties assigned to you.'),
    ('scheduling.view', 'View Schedules & Campus Venues', 'Browse the institution''s test, exam and event calendar and check classroom and area availability.'),
    ('scheduling.book', 'Schedule Tests, Exams & Events', 'Schedule tests, exams and events for classes and students you teach inside available classrooms or areas.'),
    ('scheduling.manage', 'Manage Campus Venues & Scheduling', 'Create and manage classrooms and areas, book school-wide or cross-grade exams and events, assign supervisors and modify any booking.')
) AS v(id, name, description)
WHERE p.id = v.id;

DROP INDEX IF EXISTS idx_scheduled_events_inst_type_start;
DROP INDEX IF EXISTS idx_scheduled_events_inst_type_status_start;
